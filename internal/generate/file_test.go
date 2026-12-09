package generate

import (
	"slices"
	"testing"
)

func TestBlockNames(t *testing.T) {
	file := NewFile("result", "example.com/result")
	body := file.NewBlock()
	outer := body.Name("value")
	first, second := body.Block(), body.Block()
	names := []string{
		outer.Name,
		first.Name("value").Name,
		second.Name("value").Name,
		first.Name("err").Name,
		second.Name("err").Name,
		file.Import("example.com/value", "value"),
		body.Name("value").Name,
		first.Name("value").Name,
	}
	want := []string{"value", "value2", "value2", "err", "err", "value3", "value2", "value4"}
	if !slices.Equal(names, want) {
		t.Fatalf("allocated names %v, want %v", names, want)
	}
}
