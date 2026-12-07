//go:build darwin

package main

import "testing"

func TestAuxiliaryCollectionBehavior(t *testing.T) {
	const managed uintptr = 1 << 2
	cases := []struct {
		name string
		in   uintptr
		want uintptr
	}{
		{
			name: "from fullScreenNone",
			in:   nsWindowCollectionBehaviorFullScreenNone,
			want: nsWindowCollectionBehaviorMoveToActiveSpace | nsWindowCollectionBehaviorFullScreenAuxiliary,
		},
		{
			name: "from fullScreenPrimary and canJoinAllSpaces",
			in:   nsWindowCollectionBehaviorCanJoinAllSpaces | nsWindowCollectionBehaviorFullScreenPrimary,
			want: nsWindowCollectionBehaviorMoveToActiveSpace | nsWindowCollectionBehaviorFullScreenAuxiliary,
		},
		{
			name: "preserves unrelated flags",
			in:   managed | nsWindowCollectionBehaviorFullScreenNone | nsWindowCollectionBehaviorCanJoinAllSpaces,
			want: managed | nsWindowCollectionBehaviorMoveToActiveSpace | nsWindowCollectionBehaviorFullScreenAuxiliary,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := auxiliaryCollectionBehavior(tc.in)
			if got != tc.want {
				t.Fatalf("auxiliaryCollectionBehavior(%#x) = %#x, want %#x", tc.in, got, tc.want)
			}
		})
	}
}
