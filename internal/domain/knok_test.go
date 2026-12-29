package domain

import (
	"encoding/json"
	"testing"
)

func TestApplyExtractedMetadataKeepsManualFields(t *testing.T) {
	title := "Auto title"
	k := &Knok{Title: &title, Metadata: map[string]interface{}{"image": "auto.jpg", "description": "auto"}}
	k.SetManualField("image", true)
	k.Metadata["image"] = "mine.jpg"

	// Metadata goes through JSONB between the edit and the re-extraction
	raw, err := json.Marshal(k.Metadata)
	if err != nil {
		t.Fatal(err)
	}
	k.Metadata = nil
	if err := json.Unmarshal(raw, &k.Metadata); err != nil {
		t.Fatal(err)
	}

	k.ApplyExtractedMetadata(map[string]interface{}{"title": "New title", "image": "new.jpg", "description": "new"})
	if k.Metadata["image"] != "mine.jpg" {
		t.Errorf("manual image overwritten: %v", k.Metadata["image"])
	}
	if k.Metadata["description"] != "new" || *k.Title != "New title" {
		t.Errorf("automatic fields not refreshed: %v / %v", k.Metadata["description"], *k.Title)
	}

	// Unpinning lets the next extraction win again
	k.SetManualField("image", false)
	k.ApplyExtractedMetadata(map[string]interface{}{"title": "New title", "image": "new.jpg"})
	if k.Metadata["image"] != "new.jpg" {
		t.Errorf("unpinned image not refreshed: %v", k.Metadata["image"])
	}
}

func TestApplyExtractedMetadataKeepsManualTitle(t *testing.T) {
	title := "My title"
	k := &Knok{Title: &title}
	k.SetManualField("title", true)
	k.ApplyExtractedMetadata(map[string]interface{}{"title": "Unknown Title"})
	if *k.Title != "My title" {
		t.Errorf("manual title overwritten: %q", *k.Title)
	}
}
