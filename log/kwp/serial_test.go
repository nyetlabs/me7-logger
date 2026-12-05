package kwp

import (
	"errors"
	"testing"
)

func TestApplyBaudSkipSame(t *testing.T) {
	cur := 10400
	calls := 0
	if err := applyBaud(&cur, 10400, func(int) error {
		calls++
		return nil
	}); err != nil || calls != 0 || cur != 10400 {
		t.Fatalf("cur=%d calls=%d err=%v", cur, calls, err)
	}
}

func TestApplyBaudDirectOK(t *testing.T) {
	cur := openBaud
	var got []int
	if err := applyBaud(&cur, 10400, func(b int) error {
		got = append(got, b)
		return nil
	}); err != nil || cur != 10400 {
		t.Fatal(err, cur)
	}
	if len(got) != 1 || got[0] != 10400 {
		t.Fatalf("%v", got)
	}
}

func TestApplyBaudBounceOnEINVAL(t *testing.T) {
	cur := 10400
	var got []int
	errInv := errors.New("invalid argument")
	if err := applyBaud(&cur, 56000, func(b int) error {
		got = append(got, b)
		if b != openBaud && cur != openBaud {
			return errInv
		}
		return nil
	}); err != nil || cur != 56000 {
		t.Fatal(err, cur, got)
	}
	if len(got) != 3 || got[0] != 56000 || got[1] != openBaud || got[2] != 56000 {
		t.Fatalf("%v", got)
	}
}
