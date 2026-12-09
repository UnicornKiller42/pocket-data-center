//go:build js

// Command pocket-data-center is the browser side: it exposes the job,
// the scheduler and the rack view to the page as window.pdc.
package main

import (
	"encoding/json"
	"syscall/js"

	"pocketdatacenter/dc"
)

var (
	job     *dc.Job
	counter dc.Counter
	keep    []js.Func // stops the Go side from freeing callbacks
)

func export(obj js.Value, name string, fn func(args []js.Value) any) {
	f := js.FuncOf(func(_ js.Value, args []js.Value) any { return fn(args) })
	keep = append(keep, f)
	obj.Set(name, f)
}

func chunkValue(c dc.Chunk) any {
	return map[string]any{"i": c.Index, "lo": c.Lo, "hi": c.Hi}
}

func main() {
	api := js.Global().Get("Object").New()

	export(api, "newJob", func(a []js.Value) any {
		job = dc.NewJob(a[0].Int(), a[1].Int())
		return job.Chunks
	})
	export(api, "addUnit", func(a []js.Value) any { return job.AddUnit(a[0].String()) })
	export(api, "start", func(a []js.Value) any { job.Start(a[0].Float()); return nil })
	export(api, "next", func(a []js.Value) any {
		c, ok := job.Next(a[0].Int(), a[1].Float())
		if !ok {
			return nil
		}
		return chunkValue(c)
	})
	export(api, "done", func(a []js.Value) any {
		return job.Done(a[0].Int(), a[1].Int(), a[2].Int(), a[3].Float())
	})
	export(api, "drop", func(a []js.Value) any { job.Drop(a[0].Int()); return nil })
	export(api, "running", func(a []js.Value) any { return job.Running })
	export(api, "count", func(a []js.Value) any { return counter.Count(a[0].Int(), a[1].Int()) })
	export(api, "spec", func(a []js.Value) any {
		out, _ := json.Marshal(dc.DefaultSpec(a[0].String(), a[1].Int(), a[2].Int()))
		return string(out)
	})
	export(api, "customSpec", func(a []js.Value) any {
		out, _ := json.Marshal(dc.CustomSpec(a[0].Int(), a[1].Int()))
		return string(out)
	})
	// configure swaps in a new kind of job and keeps the devices in the rack.
	export(api, "configure", func(a []js.Value) any {
		var s dc.Spec
		if err := json.Unmarshal([]byte(a[0].String()), &s); err != nil {
			return 0
		}
		job.Configure(s)
		return job.Chunks
	})
	// work does one chunk of a preset job: kind, hash zeros, chunk, lo, hi.
	export(api, "work", func(a []js.Value) any {
		r := counter.Work(a[0].String(), a[1].Int(), a[2].Int(), a[3].Int(), a[4].Int())
		return map[string]any{"n": r.N, "data": r.Data}
	})
	export(api, "doneValue", func(a []js.Value) any {
		return job.DoneValue(a[0].Int(), a[1].Int(), a[2].Float(), a[3].String(), a[4].Float())
	})
	export(api, "fail", func(a []js.Value) any { job.Fail(a[0].String(), a[1].Float()); return nil })
	export(api, "sitOut", func(a []js.Value) any { job.SitOut(a[0].Int()); return nil })
	export(api, "who", func(a []js.Value) any { return job.Who(a[0].Int()) })
	export(api, "mandelInfo", func(a []js.Value) any {
		return map[string]any{"cols": dc.MandelCols, "rows": dc.MandelRows, "tile": dc.MandelTile}
	})
	export(api, "hashInput", func(a []js.Value) any { return dc.HashInput(a[0].Int()) })
	export(api, "snapshot", func(a []js.Value) any {
		out, _ := json.Marshal(job.Snapshot(a[0].Float()))
		return string(out)
	})
	export(api, "render", func(a []js.Value) any {
		var s dc.State
		if err := json.Unmarshal([]byte(a[0].String()), &s); err != nil {
			return "bad state: " + err.Error()
		}
		return dc.Render(s, a[1].Int(), a[2].Int())
	})

	export(api, "pack", func(a []js.Value) any {
		code, err := dc.Pack(a[0].String(), a[1].String())
		if err != nil {
			return ""
		}
		return code
	})
	export(api, "unpack", func(a []js.Value) any {
		kind, sdp, err := dc.Unpack(a[0].String())
		if err != nil {
			return map[string]any{"error": err.Error()}
		}
		return map[string]any{"type": kind, "sdp": sdp}
	})

	js.Global().Set("pdc", api)
	if ready := js.Global().Get("pdcReady"); ready.Type() == js.TypeFunction {
		ready.Invoke()
	}
	select {}
}
