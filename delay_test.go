package main

import (
	"strconv"
	"testing"
)

func TestDelay(t *testing.T) {
	for n := 10; n <= 60000; n++ {
		got, e := parseDelay(strconv.Itoa(n))
		if e != nil || got != n {
			t.Fatal(n, got, e)
		}
	}
	for _, s := range []string{"", "0", "9", "60001", "-10", "10.5", "abc", "1e3", "+10", "99999999999999999999999999"} {
		if _, e := parseDelay(s); e == nil {
			t.Fatal(s)
		}
	}
	for _, x := range [][3]int{{250, 10, 260}, {250, -10, 240}, {35, 10, 45}, {10, -10, 10}, {60000, 10, 60000}, {59995, 10, 60000}, {15, -10, 10}} {
		if got := stepDelay(x[0], x[1]); got != x[2] {
			t.Fatal(x, got)
		}
	}
}
