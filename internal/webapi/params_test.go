package webapi

import "testing"

func TestParamsMaxContext(t *testing.T) {
	cases := []struct {
		in   string
		want int
		ok   bool
	}{
		{"0", 0, true},
		{"-1", -1, true},
		{"4", 4, true},
		{"-2", 0, false},
		{"x", 0, false},
	}
	for _, tc := range cases {
		p, err := ParamsFromMap(map[string]string{"max_context": tc.in})
		if tc.ok {
			if err != nil || p.MaxContext != tc.want {
				t.Errorf("max_context=%q -> %d, %v; want %d", tc.in, p.MaxContext, err, tc.want)
			}
			continue
		}
		if err == nil {
			t.Errorf("max_context=%q should be rejected", tc.in)
		}
	}
}
