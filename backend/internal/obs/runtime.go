package obs

import (
	"runtime"
	"runtime/metrics"
	"time"
)

// RegisterRuntime adds the process metrics every dashboard needs: goroutines, heap, GC and uptime. The goroutine
// count is the quickest sign of a leak under load (plan §7.1: back to baseline after shutdown).
func RegisterRuntime(r *Registry, started time.Time) {
	r.GaugeFunc("go_goroutines", "Number of goroutines.", func() float64 { return float64(runtime.NumGoroutine()) })
	r.GaugeFunc("go_memory_heap_bytes", "Bytes in live and not-yet-swept heap objects.", readUint("/memory/classes/heap/objects:bytes"))
	r.GaugeFunc("go_memory_total_bytes", "All memory mapped by the Go runtime (compare with GOMEMLIMIT).", readUint("/memory/classes/total:bytes"))
	r.CounterFunc("go_gc_cycles_total", "Completed GC cycles.", readUint("/gc/cycles/total:gc-cycles"))
	r.GaugeFunc("process_start_time_seconds", "Start time of the process, Unix seconds.",
		func() float64 { return float64(started.Unix()) })
}

func readUint(name string) func() float64 {
	return func() float64 {
		s := []metrics.Sample{{Name: name}}
		metrics.Read(s)
		if s[0].Value.Kind() != metrics.KindUint64 {
			return 0
		}
		return float64(s[0].Value.Uint64())
	}
}
