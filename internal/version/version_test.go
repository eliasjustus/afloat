package version

import "testing"

func TestNewer(t *testing.T) {
	order := []string{"0.1", "0.1.1", "0.2", "0.10", "1.0", "1.0.9", "1.0.10", "1.1", "9999.0"}
	for i, a := range order {
		for j, b := range order {
			if Newer(a, b) != (i > j) {
				t.Errorf("Newer(%s, %s) = %v", a, b, !(i > j))
			}
		}
	}
	if Newer("1.0.0", "1.0") || Newer("1.0", "1.0.0") {
		t.Error("1.0 and 1.0.0 are one version")
	}
	for _, v := range []string{"", "1", "1.", ".1", "1.2.3.4", "v1.2", "1.02", "1.-2", "1.+2", "1.2-rc", "1.2 ", "1.99999", "1.2/..", "built from source", "٣.1"} {
		if Is(v) || Newer(v, "0.1") || Newer("9.9", v) {
			t.Errorf("%q counts as a version", v)
		}
	}
}

func TestString(t *testing.T) {
	defer func(n, c string) { Number, Commit = n, c }(Number, Commit)
	for _, c := range [][3]string{{"", "", "built from source"}, {"", "abc1234-dirty", "built from source, abc1234-dirty"}, {"1.4", "abc1234", "1.4"}} {
		if Number, Commit = c[0], c[1]; String() != c[2] {
			t.Errorf("%q, want %q", String(), c[2])
		}
	}
}
