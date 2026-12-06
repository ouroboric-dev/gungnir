package gungnir

import "testing"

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
