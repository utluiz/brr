package platform

import (
	"testing"

	"github.com/zalando/go-keyring"
)

// The test keeps its secrets in memory: the system's store is the user's.
func TestKeys(t *testing.T) {
	keyring.MockInit()
	var keys Keys
	if got, err := keys.Key("openai"); got != "" || err != nil {
		t.Fatalf("a key that is not kept: %q, %v", got, err)
	}
	if err := keys.ForgetKey("openai"); err != nil {
		t.Errorf("forgetting a key that is not kept: %v", err)
	}
	if err := keys.SetKey("openai", "sk-test"); err != nil {
		t.Fatal(err)
	}
	if got, err := keys.Key("openai"); got != "sk-test" || err != nil {
		t.Errorf("the key that was kept: %q, %v", got, err)
	}
	if got, _ := keys.Key("groq"); got != "" {
		t.Errorf("another service gets %q", got)
	}
	if err := keys.ForgetKey("openai"); err != nil {
		t.Fatal(err)
	}
	if got, _ := keys.Key("openai"); got != "" {
		t.Errorf("a forgotten key is still %q", got)
	}
}
