package dc

import "sort"

// Chunk is one slice of the job: the numbers from Lo up to (not
// including) Hi.
type Chunk struct {
	Index int `json:"i"`
	Lo    int `json:"lo"`
	Hi    int `json:"hi"`
}

// Unit is one device in the rack.
type Unit struct {
	ID      int     `json:"id"`
	Name    string  `json:"name"`
	Online  bool    `json:"online"`
	Done    int     `json:"done"`  // chunks finished
	Busy    int     `json:"busy"`  // chunks handed out, not yet back
	Found   int     `json:"found"` // primes this unit found
	Rate    float64 `json:"rate"`  // chunks per second
	firstMs float64 // when this unit got its first chunk in this run
	lastMs  float64 // when this unit last finished a chunk
}

// Job is the whole task and the queue of chunks still to hand out.
// Devices pull chunks one at a time, so a faster device simply comes
// back sooner and ends up doing more of the work.
type Job struct {
	N         int
	ChunkSize int
	Chunks    int

	pending  []int       // chunk indexes not yet handed out, in order
	owner    map[int]int // chunk index -> unit id, for chunks in flight
	counts   map[int]int // chunk index -> primes found
	units    map[int]*Unit
	nextID   int
	Running  bool
	startMs  float64
	finishMs float64
}

// NewJob splits "count primes below n" into chunks of chunkSize numbers.
func NewJob(n, chunkSize int) *Job {
	if chunkSize < 1 {
		chunkSize = 1
	}
	j := &Job{
		N:         n,
		ChunkSize: chunkSize,
		Chunks:    (n + chunkSize - 1) / chunkSize,
		units:     map[int]*Unit{},
		nextID:    1,
	}
	j.reset()
	return j
}

func (j *Job) reset() {
	j.pending = make([]int, j.Chunks)
	for i := range j.pending {
		j.pending[i] = i
	}
	j.owner = map[int]int{}
	j.counts = map[int]int{}
	j.Running = false
	j.startMs, j.finishMs = 0, 0
	for _, u := range j.units {
		u.Done, u.Busy, u.Found, u.Rate = 0, 0, 0, 0
		u.firstMs, u.lastMs = 0, 0
	}
}

// ChunkAt returns the range for a chunk index.
func (j *Job) ChunkAt(i int) Chunk {
	lo := i * j.ChunkSize
	hi := lo + j.ChunkSize
	if hi > j.N {
		hi = j.N
	}
	return Chunk{Index: i, Lo: lo, Hi: hi}
}

// AddUnit puts a new device in the rack and returns its id.
func (j *Job) AddUnit(name string) int {
	id := j.nextID
	j.nextID++
	j.units[id] = &Unit{ID: id, Name: name, Online: true}
	return id
}

// Start begins a fresh run. Finished results from an earlier run are
// cleared, and the units stay in the rack.
func (j *Job) Start(nowMs float64) {
	j.reset()
	j.Running = true
	j.startMs = nowMs
}

// Next hands the unit its next chunk. ok is false when nothing is left
// to hand out, the job is not running, or the unit is offline.
func (j *Job) Next(unit int, nowMs float64) (c Chunk, ok bool) {
	u := j.units[unit]
	if !j.Running || u == nil || !u.Online || len(j.pending) == 0 {
		return Chunk{}, false
	}
	i := j.pending[0]
	j.pending = j.pending[1:]
	j.owner[i] = unit
	u.Busy++
	if u.firstMs == 0 {
		u.firstMs = nowMs
	}
	return j.ChunkAt(i), true
}

// Done records a finished chunk. It returns false if the chunk was not
// handed to this unit (for example a late reply after a disconnect),
// in which case the count is ignored.
func (j *Job) Done(unit, index, primes int, nowMs float64) bool {
	u := j.units[unit]
	if u == nil || j.owner[index] != unit {
		return false
	}
	delete(j.owner, index)
	j.counts[index] = primes
	u.Busy--
	u.Done++
	u.Found += primes
	u.lastMs = nowMs
	if secs := (nowMs - u.firstMs) / 1000; secs > 0 {
		u.Rate = float64(u.Done) / secs
	}
	if len(j.counts) == j.Chunks {
		j.Running = false
		j.finishMs = nowMs
	}
	return true
}

// Drop takes a unit offline and puts its unfinished chunks back at the
// front of the queue so another device picks them up.
func (j *Job) Drop(unit int) {
	u := j.units[unit]
	if u == nil {
		return
	}
	u.Online = false
	var back []int
	for i, owner := range j.owner {
		if owner == unit {
			back = append(back, i)
			delete(j.owner, i)
		}
	}
	sort.Ints(back)
	j.pending = append(back, j.pending...)
	u.Busy = 0
}

// Finished reports whether every chunk has come back.
func (j *Job) Finished() bool { return j.Chunks > 0 && len(j.counts) == j.Chunks }

// Total is the sum of every finished chunk.
func (j *Job) Total() int {
	t := 0
	for _, n := range j.counts {
		t += n
	}
	return t
}

// State is a snapshot for drawing the rack, on this device or sent to
// the others.
type State struct {
	N         int     `json:"n"`
	ChunkSize int     `json:"chunkSize"`
	Chunks    int     `json:"chunks"`
	Done      int     `json:"done"`
	Running   bool    `json:"running"`
	Finished  bool    `json:"finished"`
	Total     int     `json:"total"`
	Known     int     `json:"known"` // published answer, 0 if unknown
	Seconds   float64 `json:"seconds"`
	Units     []Unit  `json:"units"`
}

// Snapshot returns the current state with units in id order.
func (j *Job) Snapshot(nowMs float64) State {
	s := State{
		N: j.N, ChunkSize: j.ChunkSize, Chunks: j.Chunks,
		Done: len(j.counts), Running: j.Running, Finished: j.Finished(),
		Total: j.Total(), Known: Known[j.N],
	}
	switch {
	case s.Finished:
		s.Seconds = (j.finishMs - j.startMs) / 1000
	case j.Running:
		s.Seconds = (nowMs - j.startMs) / 1000
	}
	ids := make([]int, 0, len(j.units))
	for id := range j.units {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		u := *j.units[id]
		if j.Running && u.Done > 0 && u.firstMs > 0 && nowMs > u.firstMs {
			u.Rate = float64(u.Done) / ((nowMs - u.firstMs) / 1000)
		}
		s.Units = append(s.Units, u)
	}
	return s
}
