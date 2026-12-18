package doorctx

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestPrivateCompanionLaunch(t *testing.T) {
	c := Local("Traveller")
	b, err := json.Marshal(c)
	if err != nil || strings.Contains(string(b), "companion") {
		t.Fatal("unexpected local bridge")
	}
	c.Companion = &CompanionLink{Socket: "/tmp/private.sock", Token: "fixture-secret"}
	b, err = json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Parse(b)
	if err != nil || got.Companion == nil || *got.Companion != *c.Companion {
		t.Fatal("lost terminal link in worker transport")
	}
	if strings.Contains(fmt.Sprintf("%+v %#v %+v", got, got.Companion, *got.Companion), "fixture-secret") {
		t.Fatal("diagnostic exposed token")
	}
}
