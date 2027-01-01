package domain

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net"
	"strings"
	"testing"
)

func TestGenerateInstantCutoutRemovesUniformBackground(t *testing.T) {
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
	_, _, _, cornerA := cutImg.At(4, 4).RGBA()
	if cornerA != 0 {
		t.Errorf("expected transparent corner after cutout, got alpha=%d", cornerA)
	}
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

func TestValidatePublicImageURLBlocksPrivateTargets(t *testing.T) {
	blocked := []string{
		"http://cdn.example.org/img.jpg",
		"https://127.0.0.1/a.png",
		"https://" + net.IPv4(10, 0, 0, 5).String() + "/a.png",
		"https://" + net.IPv4(192, 168, 1, 10).String() + "/a.png",
		"https://169.254.169.254/latest",
		"https://localhost/img.png",
		"https://node.example.ts.net/img.png",
		"https://cdn.example.org:8443/img.png",
	}
	for _, u := range blocked {
		if _, err := ValidatePublicImageURL(context.Background(), u); err == nil {
			t.Errorf("expected public image SSRF guard to block %q", u)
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
	if photos[0].StableKey != StablePhotoKey(photos[0].BaseURL) {
		t.Fatalf("expected stable key to match base URL")
	}
}

func TestNormalizeGarmentSlot(t *testing.T) {
	cases := []struct {
		slot, cat, sub, title string
		want                  string
	}{
		{"", "top", "cashmere sweater", "Cream Crewneck", "upper"},
		{"", "bottom", "straight jeans", "Dark Wash Denim", "lower"},
		{"", "dress", "midi dress", "Linen Midi Dress", "dress"},
		{"", "outerwear", "trench coat", "Camel Trench", "outerwear"},
		{"", "shoes", "ankle boots", "Leather Chelsea Boots", "shoes"},
		{"", "accessory", "crew socks", "Ribbed Cotton Crew Socks", "socks"},
		{"", "other", "bralette", "Seamless Soft Bralette", "bra"},
		{"", "other", "panties", "Cotton Brief Underwear", "underwear"},
		{"", "bag", "tote", "Leather Tote Bag", "accessory"},
		{"lower", "activewear", "leggings", "High-Rise Leggings", "lower"},
		{"upper", "activewear", "tank", "Cropped Tank", "upper"},
	}
	for _, tc := range cases {
		got := NormalizeGarmentSlot(tc.slot, tc.cat, tc.sub, tc.title)
		if got != tc.want {
			t.Errorf("NormalizeGarmentSlot(%q,%q,%q,%q) = %q, want %q", tc.slot, tc.cat, tc.sub, tc.title, got, tc.want)
		}
	}
}

func TestBuildAffiliateURLAndContentHash(t *testing.T) {
	clean := "https://www.quince.com/women/cashmere-crewneck"
	if got := BuildAffiliateURL(clean, ""); got != clean {
		t.Fatalf("expected passthrough URL, got %q", got)
	}
	wrapped := BuildAffiliateURL(clean, "https://aff.example.org/go?u={url}")
	if !strings.HasPrefix(wrapped, "https://aff.example.org/go?u=https%3A%2F%2F") {
		t.Fatalf("unexpected wrapped affiliate URL: %q", wrapped)
	}
	h1 := ComputeContentHash([]byte("hello garment"))
	h2 := ComputeContentHash([]byte("hello garment"))
	if len(h1) != 64 || h1 != h2 {
		t.Fatalf("unexpected content hash: %q", h1)
	}
}

func TestSummarizeTilesAsText(t *testing.T) {
	tiles := []SpaceTile{
		{
			Title: "My Style",
			Icon:  "✨",
			Blocks: []SpaceBlock{
				{Type: "text", Title: "Notes", Content: "Warm minimal tailoring"},
				{Type: "checklist", Title: "Must-haves", Items: []SpaceChecklistItem{{Text: "Linen blazer"}, {Text: "White sneakers"}}},
			},
		},
	}
	out := SummarizeTilesAsText(tiles)
	if !strings.Contains(out, "Warm minimal tailoring") || !strings.Contains(out, "Linen blazer") {
		t.Fatalf("unexpected tile summary: %q", out)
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

func TestStoragePathTraversalAndScopedFiles(t *testing.T) {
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
	rel, err := st.SaveScopedFile("user1", "space", "tile1", "photo.png", []byte("pngdata"))
	if err != nil {
		t.Fatalf("SaveScopedFile: %v", err)
	}
	data, etag, err := st.ReadFile(rel)
	if err != nil || string(data) != "pngdata" || etag == "" {
		t.Fatalf("ReadFile scoped failed: %v %q %q", err, string(data), etag)
	}
	if err := st.DeleteScopedDir("user1", "space", "tile1"); err != nil {
		t.Fatalf("DeleteScopedDir: %v", err)
	}
}
