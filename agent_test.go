package gungnir

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestATaskRefusesAnImageOutsideItsFolder(t *testing.T) {
	bad := []string{"../a.png", "a/../../b.png", "/etc/a.png", "", ".", "a.jpg", "a/", "shot.png/..", `..\a.png`}
	for _, p := range bad {
		if err := (Task{Images: []string{p}}).CheckImages(); err == nil {
			t.Errorf("image %q was accepted", p)
		}
	}
	if err := (Task{Images: []string{"screens/home.png", "b.png", "screens/home.png"}}).CheckImages(); err == nil {
		t.Error("a repeated image was accepted")
	}
	if err := (Task{Images: []string{"screens/home-light.png", "b.png"}}).CheckImages(); err != nil {
		t.Errorf("good images refused: %v", err)
	}
	if err := (Task{}).CheckImages(); err != nil {
		t.Errorf("a task with no images refused: %v", err)
	}
}

type pictureReader struct{}

func (pictureReader) ReadsImages() bool { return true }

func TestAnAdapterSaysWhetherItReadsImages(t *testing.T) {
	var a any = pictureReader{}
	r, ok := a.(ImageReader)
	if !ok || !r.ReadsImages() {
		t.Fatal("ImageReader not satisfied")
	}
}

func TestATaskNeverPrintsItsPlaceholder(t *testing.T) {
	address, placeholder := "http://"+strings.ToLower(rand.Text())+":8080", rand.Text()
	shows := func(s string) bool { return strings.Contains(s, address) || strings.Contains(s, placeholder) }
	gw := &SessionGateway{URL: address, Placeholder: placeholder}
	// The check finds them where they are.
	if !shows(gw.URL) || !shows(gw.Placeholder) {
		t.Fatal("the check does not find a planted value")
	}
	task := Task{Role: "planner", Gateway: gw}
	cause := errors.New("cause")
	for _, verb := range []string{"%v", "%+v", "%#v"} {
		for what, v := range map[string]any{"a task": task, "a pointer to a task": &task, "the gateway": gw, "its value": *gw} {
			if got := fmt.Sprintf(verb, v); shows(got) {
				t.Errorf("%s of %s prints it: %s", verb, what, got)
			}
			err := fmt.Errorf("session "+verb+": %w", v, cause)
			if got := fmt.Errorf("run: %w", err).Error(); shows(got) {
				t.Errorf("an error that wraps %s of %s prints it: %s", verb, what, got)
			}
		}
	}
}
