package cmd

import (
	"reflect"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/workflow"
	"github.com/spf13/cobra"
)

func TestMatchFlagsCollectEveryCondition(t *testing.T) {
	var got []workflow.Cond
	c := &cobra.Command{}
	registerMatchFlags(c, &got)
	if err := c.ParseFlags([]string{"--codec-ne", "hevc", "--height-gt", "10", "--codec-ne", "av1"}); err != nil {
		t.Fatal(err)
	}
	want := []workflow.Cond{
		{Field: "codec", Op: "ne", Value: "hevc"},
		{Field: "height", Op: "gt", Value: "10"},
		{Field: "codec", Op: "ne", Value: "av1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	for _, bad := range [][]string{{"--height-gt", "tall"}, {"--size-gt", "big"}, {"--hdr-eq", "yes"}} {
		if c.ParseFlags(bad) == nil {
			t.Errorf("%v was accepted", bad)
		}
	}
}
