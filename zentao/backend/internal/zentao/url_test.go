package zentao

import (
	"errors"
	"testing"
)

func TestBuildPath(t *testing.T) {
	got, err := BuildPath("bug", "browse", "16", "0", "all", "0", "id_desc", "355", "100", "1")
	if err != nil || got != "bug-browse-16-0-all-0-id_desc-355-100-1.json" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestBuildPathKeepsEmptySegment(t *testing.T) {
	got, err := BuildPath("bug", "browse", "16", "", "byModule", "2752")
	if err != nil || got != "bug-browse-16--byModule-2752.json" {
		t.Fatalf("%q %v", got, err)
	}
}

func TestBuildPathRejectsInjection(t *testing.T) {
	for _, bad := range []string{"1-2", "../x", "a/b", "-1", " 1", "x?y", "x&y", "x%2F"} {
		if _, err := BuildPath("bug", "view", bad); !errors.Is(err, ErrInvalidParam) {
			t.Fatalf("accepted %q (err=%v)", bad, err)
		}
	}
}

func TestBuildPathRejectsBadModule(t *testing.T) {
	if _, err := BuildPath("Bug", "browse"); err == nil {
		t.Fatal("accepted uppercase module")
	}
	if _, err := BuildPath("bug", "browse/x"); err == nil {
		t.Fatal("accepted slash in method")
	}
}

func TestParseID(t *testing.T) {
	if id, err := ParseID("24377"); err != nil || id != 24377 {
		t.Fatalf("%d %v", id, err)
	}
	for _, bad := range []string{"", "abc", "-1", "1.5", "1-2"} {
		if _, err := ParseID(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
