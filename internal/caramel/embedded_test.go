package caramel

import (
	"popcorn/internal/caramel/server"
	"testing"
)

func TestProfileBindings(t *testing.T) {
	db, err := server.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO accounts VALUES (1,'one',x'00',x'00'), (2,'two',x'00',x'00')"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = bindProfiles(db, map[string]int64{"viewer": 2}); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []map[string]int64{
		{"viewer": 1}, {"different": 2}, {"another": 1, "missing": 99},
	} {
		if _, err := bindProfiles(db, bad); err == nil {
			t.Fatalf("accepted conflicting bindings %v", bad)
		}
	}
	profiles, err := bindProfiles(db, nil)
	if err != nil || len(profiles) != 1 || profiles["viewer"] != "user-2" {
		t.Fatalf("bindings changed: %v %v", profiles, err)
	}
}
