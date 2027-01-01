package domain

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestGenerateInstantCutoutRemovesUniformBackground(t *testing.T) {
	// Create a synthetic 200x200 image with a light beige wall background and a dark navy garment square in center.
	src := image.NewNRGBA(image.Rect(0, 0, 200, 200))
	bg := color.NRGBA{R: 242, G: 238, B: 230, A: 255}
	garment := color.NRGBA{R: 28, G: 44, B: 84, A: 255}
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			if x >= 55 && x <= 145 && y >= 40 && y <= 160 {
				src.SetNRGBA(x, y, garment)
			} else {
				src.SetNRGBA(x, y, bg)
			}
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatalf("encode test image: %v", err)
	}

	res, err := ProcessUploadedGarment(buf.Bytes())
	if err != nil {
		t.Fatalf("ProcessUploadedGarment failed: %v", err)
	}
	if len(res.CutoutPNG) == 0 || len(res.OriginalBytes) == 0 {
		t.Fatalf("expected non-empty original and cutout bytes")
	}

	cutImg, err := png.Decode(bytes.NewReader(res.CutoutPNG))
	if err != nil {
		t.Fatalf("decode cutout png: %v", err)
	}
	// Corner pixel should be transparent after background removal
	_, _, _, cornerA := cutImg.At(4, 4).RGBA()
	if cornerA != 0 {
		t.Errorf("expected transparent corner after cutout, got alpha=%d", cornerA)
	}
	// Center pixel should be opaque navy garment
	_, _, _, centerA := cutImg.At(cutoutCanvasSize/2, cutoutCanvasSize/2).RGBA()
	if centerA == 0 {
		t.Errorf("expected opaque center garment pixel")
	}
}

func TestValidateSharedAlbumURLSSRFGuard(t *testing.T) {
	valid := []string{
		"https://photos.app.goo.gl/abc123XYZ",
		"https://photos.google.com/share/AF1QipExample?key=test",
	}
	for _, u := range valid {
		if _, err := ValidateSharedAlbumURL(u); err != nil {
			t.Errorf("expected valid shared album url %q, got err: %v", u, err)
		}
	}

	blocked := []string{
		"http://photos.app.goo.gl/abc",
		"https://127.0.0.1/secret",
		"https://169.254.169.254/latest/meta-data",
		"https://evil.example.com/share/abc",
		"https://photos.google.com:8443/share/abc",
		"file:///etc/passwd",
	}
	for _, u := range blocked {
		if _, err := ValidateSharedAlbumURL(u); err == nil {
			t.Errorf("expected SSRF guard to block %q", u)
		}
	}
}

func TestExtractSharedAlbumPhotos(t *testing.T) {
	sampleHTML := `
		<script>
		var data = [
			"https://lh3.googleusercontent.com/pw/AP1GczN0123456789abcdefghijklmnopqrstuvwxyzABCDE",
			"https://lh3.googleusercontent.com/pw/AP1GczN0123456789abcdefghijklmnopqrstuvwxyzABCDE=w400",
			"https://lh3.googleusercontent.com/pw/AP1GczM9876543210zyxwvutsrqponmlkjihgfedcbaFGHIJ",
			"https://lh3.googleusercontent.com/a/ACg8ocAvatarIconShouldBeSkipped1234567890123456789012345"
		];
		</script>`
	photos := ExtractSharedAlbumPhotos(sampleHTML)
	if len(photos) != 2 {
		t.Fatalf("expected 2 deduplicated non-avatar photos, got %d: %+v", len(photos), photos)
	}
}

func TestExtractJSONObject(t *testing.T) {
	raw := "```json\n{\"message\":\"Hello!\",\"outfits\":[]}\n```"
	got := extractJSONObject(raw)
	if got != `{"message":"Hello!","outfits":[]}` {
		t.Fatalf("unexpected extracted json: %q", got)
	}
}

func TestDescribeWMOCodeAndDefaults(t *testing.T) {
	cond, icon := DescribeWMOCode(63)
	if cond != "Rain" || icon != "rain" {
		t.Fatalf("unexpected WMO 63: %q %q", cond, icon)
	}
	cons := DefaultConsiderations()
	if len(cons) != 6 {
		t.Fatalf("expected 6 default considerations, got %d", len(cons))
	}
}

func TestStoragePathTraversalBlocked(t *testing.T) {
	st, err := NewStorage(t.TempDir())
	if err != nil {
		t.Fatalf("NewStorage: %v", err)
	}
	if _, err := st.Resolve("../../etc/passwd"); err == nil {
		t.Fatal("expected path traversal error")
	}
	if _, err := st.SaveItemFile("../bad", "item1", "a.png", []byte("x")); err == nil {
		t.Fatal("expected segment validation error")
	}
}
