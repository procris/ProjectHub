package cli

import "testing"

func TestIdeaCLI(t *testing.T) {
	a := fixture(t)
	run(t, a, 2, "idea", " ")
	run(t, a, 2, "idea", "--project", "missing", "No")
	run(t, a, 2, "idea", "--project=", "No")
	id := run(t, a, 0, "idea", "One")
	tid := run(t, a, 0, "idea", "--project", "test", "Two")
	c := a.Load()
	p := c.Find("test")
	if len(c.Inbox) != 1 || c.Inbox[0].ID != id || len(p.Tasks) != 1 || p.Tasks[0].ID != tid || p.Tasks[0].Status != "idea" || len(p.Filter("")) != 0 {
		t.Fatal(c)
	}
}
