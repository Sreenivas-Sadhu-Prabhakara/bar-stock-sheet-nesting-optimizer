package nest

import "testing"

func TestParseMoney(t *testing.T) {
	good := map[string]Money{
		"1250":       125000,
		"1,250.5":    125050,
		"₹ 1250.50":  125050,
		"₱2,400.05":  240005,
		".75":        75,
		"":           0,
		"0":          0,
		"  3100.00 ": 310000,
	}
	for in, want := range good {
		got, err := ParseMoney(in)
		if err != nil || got != want {
			t.Errorf("ParseMoney(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"-5", "12.345", "abc", "1.2.3", "99999999999999999"} {
		if _, err := ParseMoney(bad); err == nil {
			t.Errorf("ParseMoney(%q) should fail", bad)
		}
	}
}

func TestMoneyString(t *testing.T) {
	for m, want := range map[Money]string{0: "0.00", 5: "0.05", 125050: "1250.50", -120: "-1.20"} {
		if got := m.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", m, got, want)
		}
	}
}

func TestMulDivRoundsHalfUp(t *testing.T) {
	if got := MulDiv(100, 1, 3); got != 33 {
		t.Errorf("got %d", got)
	}
	if got := MulDiv(100, 2, 3); got != 67 {
		t.Errorf("got %d", got)
	}
	if got := MulDiv(5, 1, 2); got != 3 {
		t.Errorf("got %d", got)
	}
	if got := MulDiv(100, 1, 0); got != 0 {
		t.Errorf("zero denominator gave %d", got)
	}
	// No overflow on the way through.
	if got := MulDiv(maxMoney, 1e9, 1e9); got != maxMoney {
		t.Errorf("got %d", got)
	}
}

func TestAllocateAddsUpExactly(t *testing.T) {
	shares, err := Allocate(100, []int64{1, 1, 1})
	if err != nil {
		t.Fatal(err)
	}
	if shares[0]+shares[1]+shares[2] != 100 || shares[0] != 34 || shares[1] != 33 {
		t.Errorf("got %v", shares)
	}
	shares, _ = Allocate(1000, []int64{3, 0, 7})
	if shares[0] != 300 || shares[1] != 0 || shares[2] != 700 {
		t.Errorf("got %v", shares)
	}
	shares, _ = Allocate(7, []int64{0, 0})
	if shares[0] != 0 || shares[1] != 0 {
		t.Errorf("zero weights should give nothing, got %v", shares)
	}
	if _, err := Allocate(5, []int64{-1}); err == nil {
		t.Error("negative weight accepted")
	}
	if _, err := Allocate(-5, []int64{1}); err == nil {
		t.Error("negative total accepted")
	}
	// Many uneven weights still sum exactly.
	weights := []int64{2995, 1210, 1210, 455, 455, 455}
	shares, _ = Allocate(349999, weights)
	var sum Money
	for _, s := range shares {
		sum += s
	}
	if sum != 349999 {
		t.Errorf("shares sum to %d", sum)
	}
}

func TestPercentBP(t *testing.T) {
	if got := PercentBP(9234); got != "92.34%" {
		t.Errorf("got %q", got)
	}
	if got := basisPoints(1, 3); got != 3333 {
		t.Errorf("got %d", got)
	}
	if got := basisPoints(1, 0); got != 0 {
		t.Errorf("got %d", got)
	}
}
