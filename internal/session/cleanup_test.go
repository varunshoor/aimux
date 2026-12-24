package session

import (
	"testing"
)

func TestCleanupScope(t *testing.T) {
	const sessions = "321\t$0\t\tother\n321\t$2\t1\t_aimux"
	for _, tc := range []struct{ rows, owner, pid, want string }{
		{sessions, "$1", "321", "$2"},
		{sessions, "$0", "321", ""},
		{sessions, "$2", "321", ""},
		{sessions, "$1", "456", ""},
		{sessions + "\n321\t$1\t\tstill alive", "$1", "321", ""},
		{"321\t$2\t\t_aimux", "$1", "321", ""},
		{"321\t$2\t1\tother", "$1", "321", ""},
		{sessions + "\nmalformed", "$1", "321", ""},
	} {
		if got := cleanupPool(tc.rows, tc.owner, tc.pid); got != tc.want {
			t.Fatalf("%+v got %q", tc, got)
		}
	}
}
