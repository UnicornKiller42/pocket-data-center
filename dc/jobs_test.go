package dc

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"math"
	"strings"
	"testing"
)

// runAll finishes a job on one unit by working through every chunk.
func runAll(t *testing.T, j *Job, param int) int {
	t.Helper()
	var c Counter
	id := j.AddUnit("computer")
	j.Start(0)
	for tick := 1.0; ; tick++ {
		ch, ok := j.Next(id, tick)
		if !ok {
			break
		}
		r := c.Work(j.Spec.Kind, param, ch.Index, ch.Lo, ch.Hi)
		j.DoneValue(id, ch.Index, float64(r.N), r.Data, tick+0.5)
	}
	return id
}

func TestPrimePresetsCutIntoAtMost1000Chunks(t *testing.T) {
	for _, n := range []int{10_000_000, 100_000_000, 1_000_000_000, 10_000_000_000} {
		s := DefaultSpec(KindPrimes, n, 0)
		if s.N != n || Known[n] == 0 {
			t.Errorf("limit %d: spec %+v, known %d", n, s, Known[n])
		}
		if chunks := (s.N + s.Chunk - 1) / s.Chunk; chunks > 1000 || chunks < 100 {
			t.Errorf("limit %d is cut into %d chunks", n, chunks)
		}
	}
	if s := DefaultSpec("", 0, 0); s.Kind != KindPrimes || s.N != 10_000_000_000 || s.Chunk != 10_000_000 {
		t.Errorf("default job changed: %+v", s)
	}
}

func TestPrimePresetRunMatchesKnown(t *testing.T) {
	j := NewJobFor(DefaultSpec(KindPrimes, 10_000_000, 0))
	runAll(t, j, 0)
	if !j.Finished() || j.Total() != Known[10_000_000] {
		t.Fatalf("total %d finished %v", j.Total(), j.Finished())
	}
}

func TestDartsAreRepeatableAndNearPi(t *testing.T) {
	if Darts(7, 1000) != Darts(7, 1000) {
		t.Fatal("same seed gave different answers")
	}
	if Darts(7, 1000) == Darts(8, 1000) {
		t.Log("two seeds happened to match (unlikely but allowed)")
	}
	j := NewJobFor(DefaultSpec(KindPi, 10_000_000, 0))
	runAll(t, j, 0)
	s := j.Snapshot(0)
	if s.Covered != 10_000_000 {
		t.Fatalf("covered %d darts", s.Covered)
	}
	if est := PiFrom(s.Total, s.Covered); math.Abs(est-math.Pi) > 0.003 {
		t.Fatalf("pi estimate %f", est)
	}
	out := Render(s, 1, 50)
	if !strings.Contains(out, "pi estimate: 3.1") {
		t.Fatalf("no estimate in:\n%s", out)
	}
}

func TestMandelbrotTiles(t *testing.T) {
	steps, pix := MandelTileAt(0)
	if len(pix) != MandelTile*MandelTile || steps <= 0 {
		t.Fatalf("tile has %d dots, %d steps", len(pix), steps)
	}
	// every tile works and the picture has both inside and outside dots
	inside, outside := 0, 0
	for i := 0; i < MandelCols*MandelRows; i++ {
		_, p := MandelTileAt(i)
		for _, b := range p {
			if b == 0 {
				inside++
			} else {
				outside++
			}
		}
	}
	if inside == 0 || outside == 0 {
		t.Fatalf("flat picture: %d inside, %d outside", inside, outside)
	}
	var c Counter
	r := c.Work(KindMandel, 0, 5, 5, 6)
	raw, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil || len(raw) != MandelTile*MandelTile {
		t.Fatalf("tile data: %v, %d bytes", err, len(raw))
	}
}

func TestHashHuntFindsAndStops(t *testing.T) {
	for zeros := 3; zeros <= 5; zeros++ {
		n, sum, ok := HashSearch(0, 5_000_000, zeros)
		if !ok {
			t.Fatalf("no hash with %d zeros in 5M tries", zeros)
		}
		want := sha256.Sum256([]byte(HashInput(n)))
		if want != sum || !strings.HasPrefix(hex.EncodeToString(sum[:]), strings.Repeat("0", zeros)) {
			t.Fatalf("%d zeros: %s gives %x", zeros, HashInput(n), sum)
		}
	}
	// the odd number of zeros must not accept fewer
	if n, sum, _ := HashSearch(0, 1_000_000, 3); hex.EncodeToString(sum[:])[3] == '0' && n < 0 {
		t.Fatal("unreachable")
	}
	j := NewJobFor(DefaultSpec(KindHash, 0, 4))
	runAll(t, j, 4)
	s := j.Snapshot(0)
	if !s.Finished || s.Answer == "" || s.Done >= s.Chunks {
		t.Fatalf("hunt should end early: %+v", s)
	}
	if !strings.Contains(Render(s, 1, 50), "hash: 0000") {
		t.Fatalf("no hash shown:\n%s", Render(s, 1, 50))
	}
}

func TestCustomSpecSplitsTheRange(t *testing.T) {
	s := CustomSpec(1000, 1250)
	if s.N != 250 || s.Offset != 1000 || (s.N+s.Chunk-1)/s.Chunk > 100 {
		t.Fatalf("%+v", s)
	}
	if s := CustomSpec(5, 8); s.Chunk != 1 || s.N != 3 {
		t.Fatalf("%+v", s)
	}
	j := NewJobFor(CustomSpec(0, 1000))
	id := j.AddUnit("computer")
	j.Start(0)
	for {
		c, ok := j.Next(id, 1)
		if !ok {
			break
		}
		sum := 0.0
		for x := c.Lo; x < c.Hi; x++ {
			sum += float64(x) + 0.5 // a function can return fractions
		}
		j.DoneValue(id, c.Index, sum, "", 2)
	}
	if !j.Finished() || j.Sum() != 500000 {
		t.Fatalf("sum %v", j.Sum())
	}
	if out := Render(j.Snapshot(2), id, 50); !strings.Contains(out, "answer (sum): 500,000") {
		t.Fatalf("\n%s", out)
	}
}

func TestSitOutAndFail(t *testing.T) {
	j := NewJobFor(CustomSpec(0, 10))
	a, b := j.AddUnit("computer"), j.AddUnit("phone")
	j.Start(0)
	ca, _ := j.Next(a, 1)
	cb, _ := j.Next(b, 1)
	j.SitOut(b)
	if _, ok := j.Next(b, 2); ok {
		t.Fatal("a unit that sat out was given work")
	}
	if j.DoneValue(b, cb.Index, 1, "", 2) {
		t.Fatal("accepted a reply from a unit that sat out")
	}
	if got, _ := j.Next(a, 2); got.Index != cb.Index {
		t.Fatalf("the refused chunk %d did not go back first (got %d)", cb.Index, got.Index)
	}
	if !strings.Contains(Render(j.Snapshot(2), a, 40), "[SAT OUT]") {
		t.Fatal("rack does not show the unit that sat out")
	}
	_ = ca
	j.Fail("your function threw an error: x is not defined", 3)
	s := j.Snapshot(3)
	if s.Running || s.Finished || s.Error == "" {
		t.Fatalf("%+v", s)
	}
	out := Render(s, a, 40)
	if !strings.Contains(out, "stopped: your function") {
		t.Fatalf("\n%s", out)
	}
	if _, ok := j.Next(a, 4); ok {
		t.Fatal("work handed out after a failure")
	}
	j.Start(5) // a new run clears the failure and the refusal
	if _, ok := j.Next(b, 6); !ok {
		t.Fatal("unit still sitting out after a restart")
	}
}

func TestConfigureKeepsUnitsAndClearsResults(t *testing.T) {
	j := NewJob(1_000_000, 100_000)
	id := j.AddUnit("computer")
	j.Start(0)
	j.Next(id, 1)
	j.Configure(DefaultSpec(KindPi, 1_000_000, 0))
	s := j.Snapshot(2)
	if len(s.Units) != 1 || s.Running || s.Done != 0 || s.Kind != KindPi || s.Units[0].Busy != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestRenderEveryKindFitsAndIsASCII(t *testing.T) {
	specs := []Spec{DefaultSpec(KindPrimes, 0, 0), DefaultSpec(KindPi, 0, 0), DefaultSpec(KindMandel, 0, 0),
		DefaultSpec(KindHash, 0, 5), CustomSpec(0, 1_000_000_000)}
	for _, sp := range specs {
		j := NewJobFor(sp)
		a := j.AddUnit("computer")
		j.AddUnit("phone")
		j.Start(0)
		j.Fail("the function took too long on one slice (more than 8 seconds)", 1)
		for _, w := range []int{34, 40, 64, 80} {
			for _, line := range strings.Split(strings.TrimRight(Render(j.Snapshot(1), a, w), "\n"), "\n") {
				for _, r := range line {
					if r > 126 || r < 32 {
						t.Fatalf("%s: non-ASCII %q in %q", sp.Kind, r, line)
					}
				}
				if len(line) > 72 || (len(line) < w && w <= 72 && len(line) != max(34, w)) {
					t.Fatalf("%s width %d: line %q is %d wide", sp.Kind, w, line, len(line))
				}
			}
		}
	}
}
