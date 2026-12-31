//go:build review_repro

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast/astcodec"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/pack"
)

func main() {
	const n = 20000
	data := []byte{0} // empty string table
	// streamLen: numKinds (76), 76 counts each claiming n nodes, 9 section lengths (0)
	sl := []byte{76}
	for i := 0; i < 76; i++ {
		sl = binary.AppendUvarint(sl, n)
	}
	for i := 0; i < 9; i++ {
		sl = append(sl, 0)
	}
	for _, l := range []int{len(sl), n, 0, 0, 0, 0, 0, 0, 0} {
		data = binary.AppendUvarint(data, uint64(l))
	}
	data = append(data, sl...)
	data = append(data, make([]byte, n)...)
	r, err := pack.NewReader(data)
	if err != nil {
		panic(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	d := astcodec.NewDecoder(r)
	d.Allocate()
	runtime.ReadMemStats(&after)
	alloc := after.TotalAlloc - before.TotalAlloc
	fmt.Printf("input bytes: %d\nAllocate err: %v\nallocated: %.1f MB (%.0fx input)\n",
		len(data), d.Err(), float64(alloc)/1e6, float64(alloc)/float64(len(data)))
	if d.Err() == nil && alloc > 100*1024*1024 && alloc > 1000*uint64(len(data)) {
		fmt.Println("BUG REPRODUCED: corrupt node counts allocate far more than the input before the field section is validated")
	} else {
		fmt.Println("NOT REPRODUCED")
		os.Exit(1)
	}
}
