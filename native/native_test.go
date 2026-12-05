package native_test

import (
	"errors"
	"testing"

	"github.com/ironpark/ggwd/native"
)

func TestNilWindowWaylandPortalHelpers(t *testing.T) {
	h, rel := native.ExportWaylandHandle(nil)
	if h != "" {
		t.Fatalf("ExportWaylandHandle(nil) handle = %q, want empty", h)
	}
	if rel == nil {
		t.Fatal("ExportWaylandHandle(nil) release is nil")
	}
	rel()

	if err := native.StartWaylandDrag(nil, []native.DragOffer{{MIME: "text/uri-list", Data: []byte("file:///a\r\n")}}, nil); !errors.Is(err, native.ErrUnsupported) || !errors.Is(err, errors.ErrUnsupported) {
		t.Fatalf("StartWaylandDrag(nil) = %v, want ErrUnsupported wrapping errors.ErrUnsupported", err)
	}

	if native.ActivateWithToken(nil, "tok") {
		t.Fatal("ActivateWithToken(nil, tok) = true, want false")
	}
	if native.ActivateWithToken(nil, "") {
		t.Fatal("ActivateWithToken(nil, \"\") = true, want false")
	}
}
