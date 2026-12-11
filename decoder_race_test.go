package simdjson

import (
	"sync"
	"testing"
)

// Recursive types no other test decodes, so each one's first use is in the race below.
type (
	raceTreeA struct {
		Name     string       `json:"name"`
		Children []*raceTreeA `json:"children"`
	}
	raceListB struct {
		Next *raceListB `json:"next"`
		N    int        `json:"n"`
	}
	raceMapC struct {
		Kids map[string]*raceMapC `json:"kids"`
	}
	raceSliceD struct {
		Tree []raceSliceD `json:"tree"`
	}
)

// Many goroutines decoding a recursive type for the first time at once all get its decoder. Before
// decWaiter, a call that reached the type's stub before its compile ended resolved the stub to itself
// and recursed until the stack overflowed, which no recover can catch: the test binary died.
func TestConcurrentFirstDecodesOfARecursiveType(t *testing.T) {
	data := []byte(`{"name":"a","children":[{"name":"b","children":[]}],"next":{"next":null,"n":2},"n":1,"kids":{"x":{"kids":{}}},"tree":[{"tree":[]}]}`)
	targets := []func() any{func() any { return new(raceTreeA) }, func() any { return new(raceListB) }, func() any { return new(raceMapC) }, func() any { return new(raceSliceD) }}
	for _, target := range targets {
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 64 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if err := Unmarshal(data, target()); err != nil {
					t.Error(err)
				}
			}()
		}
		close(start)
		wg.Wait()
	}
	var a raceTreeA
	if err := Unmarshal(data, &a); err != nil || a.Name != "a" || len(a.Children) != 1 || a.Children[0].Name != "b" {
		t.Fatalf("decoded %+v, %v", a, err)
	}
}
