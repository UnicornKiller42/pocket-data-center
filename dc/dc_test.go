package dc

import (
	"strings"
	"testing"
)

func bruteCount(lo, hi int) int {
	n := 0
	for x := lo; x < hi; x++ {
		if x < 2 {
			continue
		}
		prime := true
		for d := 2; d*d <= x; d++ {
			if x%d == 0 {
				prime = false
				break
			}
		}
		if prime {
			n++
		}
	}
	return n
}

func TestCountMatchesBruteForce(t *testing.T) {
	var c Counter
	ranges := [][2]int{{0, 1}, {0, 2}, {0, 3}, {0, 100}, {2, 3}, {90, 110}, {1000, 1300}, {9973, 9974}, {49_000, 50_000}, {0, 20_000}}
	for _, r := range ranges {
		if got, want := c.Count(r[0], r[1]), bruteCount(r[0], r[1]); got != want {
			t.Errorf("Count(%d,%d) = %d, want %d", r[0], r[1], got, want)
		}
	}
}

func TestKnownCounts(t *testing.T) {
	var c Counter
	for _, n := range []int{10_000, 1_000_000, 10_000_000, 100_000_000} {
		if got := c.Count(0, n); got != Known[n] {
			t.Errorf("primes below %d = %d, want %d", n, got, Known[n])
		}
	}
}

func TestChunksCoverJobExactlyOnce(t *testing.T) {
	j := NewJob(1_000_003, 100_000)
	if j.Chunks != 11 {
		t.Fatalf("chunks = %d, want 11", j.Chunks)
	}
	prev := 0
	for i := 0; i < j.Chunks; i++ {
		c := j.ChunkAt(i)
		if c.Lo != prev {
			t.Fatalf("chunk %d starts at %d, want %d", i, c.Lo, prev)
		}
		prev = c.Hi
	}
	if prev != 1_000_003 {
		t.Fatalf("last chunk ends at %d", prev)
	}
}

// runJob simulates devices of different speeds pulling chunks: a unit
// with speed k finishes a chunk every 1/k time steps.
func runJob(t *testing.T, j *Job, speeds map[int]int) {
	t.Helper()
	var c Counter
	j.Start(1)
	now := 1.0
	for step := 0; !j.Finished(); step++ {
		if step > 100_000 {
			t.Fatal("job never finished")
		}
		now += 10
		for id, speed := range speeds {
			for k := 0; k < speed; k++ {
				ch, ok := j.Next(id, now)
				if !ok {
					break
				}
				j.Done(id, ch.Index, c.Count(ch.Lo, ch.Hi), now)
			}
		}
	}
}

func TestTwoDevicesSplitAndAgree(t *testing.T) {
	j := NewJob(10_000_000, 250_000)
	fast := j.AddUnit("laptop")
	slow := j.AddUnit("phone")
	runJob(t, j, map[int]int{fast: 3, slow: 1})
	s := j.Snapshot(0)
	if s.Total != Known[10_000_000] {
		t.Fatalf("total = %d, want %d", s.Total, Known[10_000_000])
	}
	byID := map[int]Unit{}
	for _, u := range s.Units {
		byID[u.ID] = u
	}
	if byID[fast].Done+byID[slow].Done != j.Chunks {
		t.Fatalf("done chunks do not add up: %+v", byID)
	}
	if byID[slow].Done == 0 {
		t.Fatal("slow device got no work")
	}
	if byID[fast].Done <= byID[slow].Done {
		t.Fatalf("fast device did %d chunks, slow did %d", byID[fast].Done, byID[slow].Done)
	}
	if byID[fast].Found+byID[slow].Found != s.Total {
		t.Fatal("per unit counts do not add up to the total")
	}
}

func TestSingleDeviceDoesEverything(t *testing.T) {
	j := NewJob(1_000_000, 100_000)
	solo := j.AddUnit("laptop")
	runJob(t, j, map[int]int{solo: 1})
	s := j.Snapshot(0)
	if !s.Finished || s.Total != Known[1_000_000] || s.Units[0].Done != j.Chunks {
		t.Fatalf("solo run: %+v", s)
	}
}

func TestDropPutsWorkBack(t *testing.T) {
	var c Counter
	j := NewJob(1_000_000, 100_000)
	a := j.AddUnit("laptop")
	b := j.AddUnit("phone")
	j.Start(1)
	lost, _ := j.Next(b, 2)
	j.Drop(b)
	if j.Done(b, lost.Index, 999, 3) {
		t.Fatal("late answer from a dropped unit was accepted")
	}
	if _, ok := j.Next(b, 3); ok {
		t.Fatal("offline unit got work")
	}
	first, _ := j.Next(a, 3)
	if first.Index != lost.Index {
		t.Fatalf("dropped chunk %d was not handed out first (got %d)", lost.Index, first.Index)
	}
	j.Done(a, first.Index, c.Count(first.Lo, first.Hi), 4)
	for {
		ch, ok := j.Next(a, 5)
		if !ok {
			break
		}
		j.Done(a, ch.Index, c.Count(ch.Lo, ch.Hi), 5)
	}
	if !j.Finished() || j.Total() != Known[1_000_000] {
		t.Fatalf("after drop: finished=%v total=%d", j.Finished(), j.Total())
	}
}

func TestDoneRejectsWrongOwnerAndDuplicates(t *testing.T) {
	j := NewJob(1000, 100)
	a := j.AddUnit("a")
	b := j.AddUnit("b")
	j.Start(1)
	ch, _ := j.Next(a, 1)
	if j.Done(b, ch.Index, 5, 2) {
		t.Fatal("unit b finished a chunk it never got")
	}
	if !j.Done(a, ch.Index, 25, 2) || j.Done(a, ch.Index, 25, 2) {
		t.Fatal("duplicate result was not rejected")
	}
}

func TestRestartClearsResults(t *testing.T) {
	j := NewJob(1_000_000, 100_000)
	a := j.AddUnit("laptop")
	runJob(t, j, map[int]int{a: 2})
	runJob(t, j, map[int]int{a: 2})
	if j.Total() != Known[1_000_000] {
		t.Fatalf("second run total = %d", j.Total())
	}
}

func TestRenderShowsShareSpeedAndThroughput(t *testing.T) {
	j := NewJob(1_000_000, 100_000)
	a := j.AddUnit("laptop")
	b := j.AddUnit("local 2")
	if idle := Render(j.Snapshot(0), a, 64); !strings.Contains(idle, "throughput 0.0 chunks/s") {
		t.Fatalf("idle rack missing throughput:\n%s", idle)
	}
	j.Start(0)
	c1, ok1 := j.Next(a, 1000)
	c2, ok2 := j.Next(b, 1000)
	if !ok1 || !ok2 {
		t.Fatal("both units should get a chunk")
	}
	j.Done(a, c1.Index, 1, 2000)
	j.Done(b, c2.Index, 1, 2000)
	out := Render(j.Snapshot(2000), a, 34)
	for _, want := range []string{"share", "50.0%", "chunks/s", "throughput 2.0 chunks/s", "local 2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestRenderIsASCIIAndFits(t *testing.T) {
	j := NewJob(1_000_000, 100_000)
	a := j.AddUnit("laptop")
	b := j.AddUnit("phone")
	runJob(t, j, map[int]int{a: 2, b: 1})
	for _, w := range []int{20, 40, 60, 100} {
		out := Render(j.Snapshot(0), a, w)
		want := w
		if want < 34 {
			want = 34
		}
		if want > 72 {
			want = 72
		}
		for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if len(l) != want {
				t.Fatalf("width %d: line %q has length %d", w, l, len(l))
			}
			for _, r := range l {
				if r > 126 {
					t.Fatalf("non ASCII rune %q", r)
				}
			}
		}
		for _, s := range []string{"laptop (you)", "phone", "[MATCH]", "78,498"} {
			if !strings.Contains(out, s) {
				t.Fatalf("width %d: render is missing %q:\n%s", w, s, out)
			}
		}
	}
}

func TestCommas(t *testing.T) {
	cases := map[int]string{0: "0", 999: "999", 1000: "1,000", 50847534: "50,847,534", -1234: "-1,234"}
	for n, want := range cases {
		if got := Commas(n); got != want {
			t.Errorf("Commas(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestBigNumbersStayExact(t *testing.T) {
	// The last chunk of the ten billion job, checked against counts
	// made by splitting it a different way.
	var a, b Counter
	lo, hi := 9_990_000_000, 10_000_000_000
	whole := a.Count(lo, hi)
	parts := 0
	for x := lo; x < hi; x += 1_000_000 {
		parts += b.Count(x, x+1_000_000)
	}
	if whole != parts || whole == 0 {
		t.Fatalf("whole=%d parts=%d", whole, parts)
	}
	// Spot check a known prime and its composite neighbours near the top.
	if a.Count(9_999_999_967, 9_999_999_968) != 1 || a.Count(9_999_999_968, 9_999_999_999) != 0 {
		t.Fatal("primes near ten billion are miscounted")
	}
}
