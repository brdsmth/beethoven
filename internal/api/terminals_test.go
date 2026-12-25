package api_test

import (
	"bufio"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Whoever can see a session watches its terminals; only whoever can prompt
// it opens, types in, resizes and closes them.
func TestTerminalAccess(t *testing.T) {
	_, srv, who := people(t, map[string]string{"bob": "member", "cy": "member"})
	owner, bob, cy := who["owner"], who["bob"], who["cy"]
	_, out := owner.call("POST", "/api/teams", `{"name":"Web"}`)
	web := field(out, "id").(string)
	_, list := owner.call("GET", "/api/people", "")
	for _, p := range list.([]any) {
		if field(p, "name") == "bob" {
			owner.call("PUT", "/api/teams/web/members/"+field(p, "id").(string), `{}`)
		}
	}
	_, out = bob.call("POST", "/api/sessions", `{"prompt":"x","team_id":"`+web+`","visibility":"workspace"}`)
	path := "/api/sessions/" + field(out, "session", "id").(string)

	code, out := bob.call("POST", path+"/terminals", "")
	if code != 201 || field(out, "by") != "person" {
		t.Fatalf("bob opens a terminal: %d %v", code, out)
	}
	term := path + "/terminals/" + field(out, "id").(string)

	for _, c := range [][3]string{{"POST", path + "/terminals", ""}, {"POST", term + "/input", `{"data":"exit\r"}`},
		{"PUT", term + "/size", `{"cols":80,"rows":24}`}, {"DELETE", term, ""}} {
		if code, _ := cy.call(c[0], c[1], c[2]); code != 403 {
			t.Errorf("cy, who only sees the session, %s %s: %d", c[0], c[1], code)
		}
	}
	if _, out := cy.call("GET", path, ""); field(out, "can_prompt") != false {
		t.Error("cy is told he can prompt")
	}
	if _, out := bob.call("GET", path, ""); field(out, "can_prompt") != true {
		t.Error("bob is told he can't prompt")
	}

	if code, out := bob.call("POST", term+"/input", `{"data":"echo watched\r"}`); code != 204 {
		t.Errorf("bob types: %d %v", code, out)
	}
	time.Sleep(200 * time.Millisecond) // printed before cy looks: replayed
	req, _ := http.NewRequest("GET", srv.URL+path+"/events", nil)
	resp, err := cy.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stop := time.AfterFunc(5*time.Second, func() { resp.Body.Close() })
	defer stop.Stop()
	listed, replayed := false, false
	for sc := bufio.NewScanner(resp.Body); !(listed && replayed) && sc.Scan(); {
		listed = listed || strings.Contains(sc.Text(), `"type":"terminals"`) && strings.Contains(sc.Text(), "shell 1")
		replayed = replayed || strings.Contains(sc.Text(), `"type":"terminal.output"`)
	}
	if !listed || !replayed {
		t.Errorf("cy watches: listed %v, output %v", listed, replayed)
	}

	if code, _ := bob.call("DELETE", term, ""); code != 204 {
		t.Errorf("bob closes it: %d", code)
	}
	if code, _ := bob.call("POST", term+"/input", `{"data":"x"}`); code != 404 {
		t.Errorf("bob types in a closed terminal: %d", code)
	}
}
