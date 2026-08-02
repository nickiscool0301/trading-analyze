package object

import "testing"

func TestListVerifiedRejectsUnboundedRequest(t *testing.T) {
	if _, err := (&Store{}).ListVerified(nil, 0); err == nil {
		t.Fatal("accepted zero list limit")
	}
}
