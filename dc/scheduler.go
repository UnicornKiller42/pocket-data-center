package dc

import (
	"math"
	"sort"
)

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
	Done    int     `json:"done"`   // chunks finished
	Busy    int     `json:"busy"`   // chunks handed out, not yet back
	Found   int     `json:"found"`  // primes (or darts, or hits) this unit found
	SitOut  bool    `json:"sitout"` // refused to run this job
	Rate    float64 `json:"rate"`   // chunks per second
	firstMs float64 // when this unit got its first chunk in this run
	lastMs  float64 // when this unit last finished a chunk
}

// Job is the whole task and the queue of chunks still to hand out.
// Devices pull chunks one at a time, so a faster device simply comes
// back sooner and ends up doing more of the work.
type Job struct {
	Spec      Spec
	N         int
	ChunkSize int
	Chunks    int

	pending  []int           // chunk indexes not yet handed out, in order
	owner    map[int]int     // chunk index -> unit id, for chunks in flight
	vals     map[int]float64 // chunk index -> number the chunk sent back
	data     map[int]string  // chunk index -> extra text the chunk sent back
	who      map[int]int     // chunk index -> unit id that finished it
	units    map[int]*Unit
	nextID   int
	Running  bool
	stopped  bool // the answer was found before every chunk was done
	answer   string
	errText  string
	startMs  float64
	finishMs float64
}

// NewJob splits "count primes below n" into chunks of chunkSize numbers.
func NewJob(n, chunkSize int) *Job {
	return NewJobFor(Spec{Kind: KindPrimes, N: n, Chunk: chunkSize})
}

// NewJobFor makes a job from a spec.
func NewJobFor(s Spec) *Job {
	j := &Job{units: map[int]*Unit{}, nextID: 1}
	j.Configure(s)
	return j
}

// Configure changes what the job is. The units stay in the rack; any
// earlier results are cleared.
func (j *Job) Configure(s Spec) {
	if s.Kind == "" {
		s.Kind = KindPrimes
	}
	if s.Chunk < 1 {
		s.Chunk = 1
	}
	if s.N < 0 {
		s.N = 0
	}
	j.Spec = s
	j.N = s.N
	j.ChunkSize = s.Chunk
	j.Chunks = (s.N + s.Chunk - 1) / s.Chunk
	j.reset()
}

func (j *Job) reset() {
	j.pending = make([]int, j.Chunks)
	for i := range j.pending {
		j.pending[i] = i
	}
	j.owner = map[int]int{}
	j.vals = map[int]float64{}
	j.data = map[int]string{}
	j.who = map[int]int{}
	j.Running = false
	j.stopped = false
	j.answer, j.errText = "", ""
	j.startMs, j.finishMs = 0, 0
	for _, u := range j.units {
		u.Done, u.Busy, u.Found, u.Rate = 0, 0, 0, 0
		u.SitOut = false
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
	if !j.Running || u == nil || !u.Online || u.SitOut || len(j.pending) == 0 {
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

// Done records a finished chunk of a job that counts things. It
// returns false if the chunk was not handed to this unit (for example a
// late reply after a disconnect), in which case the count is ignored.
func (j *Job) Done(unit, index, primes int, nowMs float64) bool {
	return j.DoneValue(unit, index, float64(primes), "", nowMs)
}

// DoneValue records a finished chunk with a number and some extra text.
// A hash hunt ends as soon as one chunk reports a find.
func (j *Job) DoneValue(unit, index int, v float64, data string, nowMs float64) bool {
	u := j.units[unit]
	if u == nil || j.owner[index] != unit {
		return false
	}
	delete(j.owner, index)
	j.vals[index] = v
	j.who[index] = unit
	if data != "" {
		j.data[index] = data
	}
	u.Busy--
	u.Done++
	u.Found += int(math.Round(v))
	u.lastMs = nowMs
	if secs := (nowMs - u.firstMs) / 1000; secs > 0 {
		u.Rate = float64(u.Done) / secs
	}
	if j.Spec.Kind == KindHash && v > 0 && !j.stopped {
		j.stopped = true
		j.answer = data
		j.stop(nowMs)
	} else if len(j.vals) == j.Chunks {
		j.stop(nowMs)
	}
	return true
}

// stop ends the run: nothing more is handed out and late replies are
// ignored.
func (j *Job) stop(nowMs float64) {
	j.Running = false
	j.finishMs = nowMs
	j.pending = nil
	j.owner = map[int]int{}
	for _, u := range j.units {
		u.Busy = 0
	}
}

// Fail ends the run with a message, for example when the user's code
// threw an error.
func (j *Job) Fail(msg string, nowMs float64) {
	if !j.Running {
		return
	}
	j.errText = msg
	j.stop(nowMs)
}

// SitOut tells the job a device will not take part in this run. Its
// unfinished chunks go back in the queue.
func (j *Job) SitOut(unit int) {
	u := j.units[unit]
	if u == nil {
		return
	}
	u.SitOut = true
	j.release(unit)
}

// release puts a unit's unfinished chunks back at the front of the queue.
func (j *Job) release(unit int) {
	var back []int
	for i, owner := range j.owner {
		if owner == unit {
			back = append(back, i)
			delete(j.owner, i)
		}
	}
	sort.Ints(back)
	j.pending = append(back, j.pending...)
	if u := j.units[unit]; u != nil {
		u.Busy = 0
	}
}

// Who returns the unit that finished a chunk, or 0.
func (j *Job) Who(index int) int { return j.who[index] }

// Drop takes a unit offline and puts its unfinished chunks back at the
// front of the queue so another device picks them up.
func (j *Job) Drop(unit int) {
	u := j.units[unit]
	if u == nil {
		return
	}
	u.Online = false
	j.release(unit)
}

// Finished reports whether every chunk has come back.
func (j *Job) Finished() bool {
	return j.errText == "" && (j.stopped || (j.Chunks > 0 && len(j.vals) == j.Chunks))
}

// Sum is the sum of every finished chunk.
func (j *Job) Sum() float64 {
	t := 0.0
	for _, v := range j.vals {
		t += v
	}
	return t
}

// Total is the sum of every finished chunk, as a whole number.
func (j *Job) Total() int { return int(math.Round(j.Sum())) }

// State is a snapshot for drawing the rack, on this device or sent to
// the others.
type State struct {
	Kind      string  `json:"kind"`
	Title     string  `json:"title"`
	Detail    string  `json:"detail"`
	Noun      string  `json:"noun"`
	N         int     `json:"n"`
	ChunkSize int     `json:"chunkSize"`
	Chunks    int     `json:"chunks"`
	Done      int     `json:"done"`
	Running   bool    `json:"running"`
	Finished  bool    `json:"finished"`
	Total     int     `json:"total"`
	Sum       float64 `json:"sum"`
	Covered   int     `json:"covered"` // numbers, darts or tries covered by finished chunks
	Answer    string  `json:"answer"`  // hash hunt: "number hash" once found
	Error     string  `json:"error"`
	Known     int     `json:"known"` // published answer, 0 if unknown
	Seconds   float64 `json:"seconds"`
	Units     []Unit  `json:"units"`
}

// Snapshot returns the current state with units in id order.
func (j *Job) Snapshot(nowMs float64) State {
	s := State{
		Kind: j.Spec.Kind, Noun: j.Spec.noun(),
		N: j.N, ChunkSize: j.ChunkSize, Chunks: j.Chunks,
		Done: len(j.vals), Running: j.Running, Finished: j.Finished(),
		Total: j.Total(), Sum: j.Sum(), Answer: j.answer, Error: j.errText,
	}
	s.Title, s.Detail = j.Spec.lines(j.Chunks)
	if j.Spec.Kind == KindPrimes {
		s.Known = Known[j.N]
	}
	for i := range j.vals {
		s.Covered += j.ChunkAt(i).Hi - j.ChunkAt(i).Lo
	}
	switch {
	case s.Finished || s.Error != "":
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
