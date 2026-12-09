package dc

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// The kinds of job the data center can run.
const (
	KindPrimes = "primes" // count the primes below N
	KindPi     = "pi"     // throw N random darts at a square and count the ones inside the circle
	KindMandel = "mandel" // draw a fractal, one tile per chunk
	KindHash   = "hash"   // look for an input whose SHA-256 starts with Param zeros
	KindCustom = "custom" // a function written by the user, run in the page
)

// Spec says what a job is and how it is cut up. It is small enough to
// send to the other devices as JSON.
type Spec struct {
	Kind   string `json:"kind"`
	N      int    `json:"n"`      // size of the whole job (numbers, darts, tiles, inputs)
	Chunk  int    `json:"chunk"`  // size of one chunk
	Param  int    `json:"param"`  // hash: how many zeros
	Offset int    `json:"offset"` // custom: first number of the range
}

// Fractal picture: 24 x 15 tiles of 40 x 40 dots, 960 x 600 dots in all.
const (
	MandelTile    = 40
	MandelCols    = 24
	MandelRows    = 15
	MandelMaxIter = 4000
	mandelCX      = -0.7436439
	mandelCY      = 0.1318259
	mandelWidth   = 0.0016
)

// HashPrefix is the text that goes in front of every number the hash
// hunt tries.
const HashPrefix = "pocket-"

// DefaultSpec returns the spec of a preset job. Unknown kinds fall back
// to the prime count.
func DefaultSpec(kind string, size, param int) Spec {
	switch kind {
	case KindPi:
		if size < 1 {
			size = 1_000_000_000
		}
		chunk := size / 100
		if chunk < 1 {
			chunk = 1
		}
		return Spec{Kind: KindPi, N: size, Chunk: chunk}
	case KindMandel:
		return Spec{Kind: KindMandel, N: MandelCols * MandelRows, Chunk: 1}
	case KindHash:
		if param < 1 {
			param = 5
		}
		if param > 6 {
			param = 6
		}
		return Spec{Kind: KindHash, N: 100_000_000, Chunk: 100_000, Param: param}
	}
	if size < 1 {
		size = 10_000_000_000
	}
	chunk := 10_000_000
	if size < 1_000_000_000 {
		chunk = size / 100
	}
	if chunk < 1 {
		chunk = 1
	}
	return Spec{Kind: KindPrimes, N: size, Chunk: chunk}
}

// CustomSpec cuts the range start..end (end not included) into at most
// 100 chunks for the user's own function.
func CustomSpec(start, end int) Spec {
	n := end - start
	if n < 1 {
		n = 1
	}
	chunks := 100
	if n < chunks {
		chunks = n
	}
	return Spec{Kind: KindCustom, N: n, Chunk: (n + chunks - 1) / chunks, Offset: start}
}

// Result is what one chunk sends back: a number to add up, and for
// some jobs a little extra text (tile pixels, or the hash that was
// found).
type Result struct {
	N    int
	Data string
}

// Work does one chunk of a preset job. index is the chunk number and
// lo..hi its range. Custom jobs are not run here: they run as code in
// the page.
func (c *Counter) Work(kind string, param, index, lo, hi int) Result {
	switch kind {
	case KindPi:
		return Result{N: Darts(index, hi-lo)}
	case KindMandel:
		sum, pix := MandelTileAt(lo)
		return Result{N: sum, Data: base64.StdEncoding.EncodeToString(pix)}
	case KindHash:
		if n, sum, ok := HashSearch(lo, hi, param); ok {
			return Result{N: 1, Data: strconv.Itoa(n) + " " + hex.EncodeToString(sum[:])}
		}
		return Result{}
	}
	return Result{N: c.Count(lo, hi)}
}

// Darts throws count random darts at the unit square and returns how
// many land inside the quarter circle. The random numbers depend only
// on seed, so a chunk gives the same answer on every device.
func Darts(seed, count int) int {
	s := uint64(seed)*0x9E3779B97F4A7C15 + 0x1234567887654321
	next := func() uint64 {
		s ^= s >> 12
		s ^= s << 25
		s ^= s >> 27
		return s * 0x2545F4914F6CDD1D
	}
	hits := 0
	const unit = 1.0 / (1 << 32)
	for i := 0; i < count; i++ {
		r := next()
		x := float64(r>>32) * unit
		y := float64(r&0xffffffff) * unit
		if x*x+y*y < 1 {
			hits++
		}
	}
	return hits
}

// PiFrom turns "hits out of darts" into an estimate of pi.
func PiFrom(hits, darts int) float64 {
	if darts == 0 {
		return 0
	}
	return 4 * float64(hits) / float64(darts)
}

// MandelTileAt draws one tile of the fractal. It returns the total
// number of steps taken (a rough measure of the work) and one byte per
// dot: 0 for dots inside the shape, 1..255 for the others, bigger the
// longer a dot took to escape.
func MandelTileAt(tile int) (steps int, pix []byte) {
	col, row := tile%MandelCols, tile/MandelCols
	w := MandelCols * MandelTile
	h := MandelRows * MandelTile
	scale := mandelWidth / float64(w)
	pix = make([]byte, MandelTile*MandelTile)
	for py := 0; py < MandelTile; py++ {
		y0 := mandelCY + (float64(row*MandelTile+py)-float64(h)/2)*scale
		for px := 0; px < MandelTile; px++ {
			x0 := mandelCX + (float64(col*MandelTile+px)-float64(w)/2)*scale
			x, y := 0.0, 0.0
			i := 0
			for ; i < MandelMaxIter && x*x+y*y <= 4; i++ {
				x, y = x*x-y*y+x0, 2*x*y+y0
			}
			steps += i
			if i == MandelMaxIter {
				pix[py*MandelTile+px] = 0
			} else {
				v := 1 + int(126.5*(1+math.Sin(float64(i)*0.12)))
				pix[py*MandelTile+px] = byte(v)
			}
		}
	}
	return steps, pix
}

// HashInput is the text the hash hunt hashes for number n.
func HashInput(n int) string { return HashPrefix + strconv.Itoa(n) }

// HashSearch tries the numbers lo..hi (hi not included) and returns the
// first one whose SHA-256 starts with zeros zero hex digits.
func HashSearch(lo, hi, zeros int) (n int, sum [32]byte, ok bool) {
	full, half := zeros/2, zeros%2 == 1
	buf := make([]byte, 0, 32)
	for n = lo; n < hi; n++ {
		buf = append(buf[:0], HashPrefix...)
		buf = strconv.AppendInt(buf, int64(n), 10)
		sum = sha256.Sum256(buf)
		good := true
		for i := 0; i < full; i++ {
			if sum[i] != 0 {
				good = false
				break
			}
		}
		if good && half && sum[full]>>4 != 0 {
			good = false
		}
		if good {
			return n, sum, true
		}
	}
	return 0, sum, false
}

// title and detail are the two header lines of the rack for a spec.
func (s Spec) lines(chunks int) (title, detail string) {
	switch s.Kind {
	case KindPi:
		return "estimate pi with " + Commas(s.N) + " darts",
			fmt.Sprintf("in %d chunks of %s darts", chunks, Commas(s.Chunk))
	case KindMandel:
		return "draw a fractal picture",
			fmt.Sprintf("in %d tiles of %d x %d dots", chunks, MandelTile, MandelTile)
	case KindHash:
		return "find a hash starting with " + strconv.Itoa(s.Param) + " zeros",
			fmt.Sprintf("in %d chunks of %s tries", chunks, Commas(s.Chunk))
	case KindCustom:
		return "your function on " + Commas(s.Offset) + " to " + Commas(s.Offset+s.N),
			fmt.Sprintf("in %d chunks of up to %s numbers", chunks, Commas(s.Chunk))
	}
	return "count primes below " + Commas(s.N),
		fmt.Sprintf("in %d chunks of %s numbers", chunks, Commas(s.Chunk))
}

// noun is what one chunk is called in the rack.
func (s Spec) noun() string {
	if s.Kind == KindMandel {
		return "tiles"
	}
	return "chunks"
}

// resultLines are the job-specific lines at the bottom of the rack.
func resultLines(s State) []string {
	var out []string
	switch s.Kind {
	case KindPi:
		out = append(out,
			"darts thrown: "+Commas(s.Covered),
			"darts inside the circle: "+Commas(s.Total),
			fmt.Sprintf("pi estimate: %.6f", PiFrom(s.Total, s.Covered)),
			"real pi:      3.141593")
	case KindMandel:
		out = append(out, fmt.Sprintf("tiles drawn: %d of %d", s.Done, s.Chunks),
			"the picture is on the first device")
	case KindHash:
		out = append(out, "tries so far: "+Commas(s.Covered))
		if s.Answer != "" {
			n, sum, _ := strings.Cut(s.Answer, " ")
			out = append(out, "found: "+HashPrefix+n)
			out = append(out, wrap("hash: ", sum)...)
		} else if s.Finished {
			out = append(out, "no luck in this range, run it again")
		}
	case KindCustom:
		out = append(out, "answer (sum): "+formatSum(s.Sum))
	default:
		out = append(out, "primes found: "+Commas(s.Total))
		switch {
		case s.Finished && s.Known > 0 && s.Known == s.Total:
			out = append(out, "known answer: "+Commas(s.Known)+"  [MATCH]")
		case s.Finished && s.Known > 0:
			out = append(out, "known answer: "+Commas(s.Known)+"  [WRONG]")
		case s.Known > 0:
			out = append(out, "known answer: "+Commas(s.Known))
		}
	}
	return out
}

// formatSum writes a sum with commas when it is a whole number.
func formatSum(v float64) string {
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return Commas(int(v))
	}
	return strconv.FormatFloat(v, 'g', 12, 64)
}

// wrap puts a long unbroken text on several lines; the lines after the
// first are indented as far as the prefix.
func wrap(prefix, text string) []string {
	const piece = 16
	var out []string
	pad := strings.Repeat(" ", len(prefix))
	for i := 0; i < len(text); i += piece {
		end := i + piece
		if end > len(text) {
			end = len(text)
		}
		p := pad
		if i == 0 {
			p = prefix
		}
		out = append(out, p+text[i:end])
	}
	return out
}
