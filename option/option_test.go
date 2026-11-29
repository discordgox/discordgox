package option

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"testing"
)

func TestOptionalPreservesZeroValues(t *testing.T) {
	type embedPatch struct {
		Color    Optional[int]    `json:"color,omitzero"`
		Disabled Optional[bool]   `json:"disabled,omitzero"`
		Title    Optional[string] `json:"title,omitzero"`
		Omitted  Optional[int]    `json:"omitted,omitzero"`
	}

	in := embedPatch{
		Color:    Some(0x000000),
		Disabled: Some(false),
		Title:    Some(""),
		Omitted:  None[int](),
	}

	b, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv2.Marshal error: %v", err)
	}
	want := `{"color":0,"disabled":false,"title":""}`
	if string(b) != want {
		t.Fatalf("got %s, want %s", b, want)
	}

	var out embedPatch
	if err := jsonv2.Unmarshal(b, &out); err != nil {
		t.Fatalf("jsonv2.Unmarshal error: %v", err)
	}
	if v, ok := out.Color.Unwrap(); !ok || v != 0 {
		t.Fatalf("Color mismatch: %v, %v", v, ok)
	}
	if v, ok := out.Disabled.Unwrap(); !ok || v != false {
		t.Fatalf("Disabled mismatch: %v, %v", v, ok)
	}
	if v, ok := out.Title.Unwrap(); !ok || v != "" {
		t.Fatalf("Title mismatch: %v, %v", v, ok)
	}
	if out.Omitted.IsSome() {
		t.Fatalf("expected Omitted to be None")
	}

	// Null in JSON unmarshals as None.
	var nullCase embedPatch
	if err := jsonv2.Unmarshal([]byte(`{"color":null}`), &nullCase); err != nil {
		t.Fatalf("unmarshal null error: %v", err)
	}
	if nullCase.Color.IsSome() {
		t.Fatal("expected JSON null to decode as None")
	}

	// Helpers
	num := 42
	if p := FromPtr(&num); p.ValueOr(0) != 42 || *p.Ptr() != 42 {
		t.Fatal("FromPtr non-nil failed")
	}
	if p := FromPtr[int](nil); p.IsSome() || p.Ptr() != nil || p.ValueOr(7) != 7 {
		t.Fatal("FromPtr nil failed")
	}
}

func TestNullableTriState(t *testing.T) {
	type memberPatch struct {
		Nick     Nullable[string] `json:"nick,omitzero"`
		Avatar   Nullable[string] `json:"avatar,omitzero"`
		Channel  Nullable[uint64] `json:"channel_id,omitzero"`
		Deaf     Nullable[bool]   `json:"deaf,omitzero"`
		EmbedIds []string         `json:"embed_ids,omitzero"`
	}

	in := memberPatch{
		Nick:     Undefined[string](),
		Avatar:   Null[string](),
		Channel:  Value[uint64](0),
		Deaf:     Value(false),
		EmbedIds: []string{},
	}

	b, err := jsonv2.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv2.Marshal error: %v", err)
	}
	want := `{"avatar":null,"channel_id":0,"deaf":false,"embed_ids":[]}`
	if string(b) != want {
		t.Fatalf("got %s, want %s", b, want)
	}

	var out memberPatch
	if err := jsonv2.Unmarshal(b, &out); err != nil {
		t.Fatalf("jsonv2.Unmarshal error: %v", err)
	}
	if !out.Nick.IsUndefined() {
		t.Fatal("expected Nick to be Undefined")
	}
	if !out.Avatar.IsNull() || out.Avatar.IsValue() || out.Avatar.ValueOr("fallback") != "fallback" {
		t.Fatal("expected Avatar to be Null")
	}
	if v, ok := out.Channel.Get(); !ok || v != 0 {
		t.Fatalf("expected Channel Value(0), got %v, %v", v, ok)
	}
	if v, ok := out.Deaf.Get(); !ok || v != false {
		t.Fatalf("expected Deaf Value(false), got %v, %v", v, ok)
	}

	// Verify encoding/json v1 compatibility as well.
	b1, err := jsonv1.Marshal(in)
	if err != nil {
		t.Fatalf("jsonv1.Marshal error: %v", err)
	}
	var out1 memberPatch
	if err := jsonv1.Unmarshal(b1, &out1); err != nil {
		t.Fatalf("jsonv1.Unmarshal error: %v", err)
	}
	if !out1.Avatar.IsNull() {
		t.Fatalf("jsonv1 expected Avatar Null")
	}

	s := "ok"
	if !NullableFromPtr(&s).IsValue() || !NullableFromPtr[string](nil).IsNull() {
		t.Fatal("NullableFromPtr helpers failed")
	}
}

func BenchmarkOptionMarshalV2(b *testing.B) {
	type patch struct {
		Nick   Nullable[string] `json:"nick,omitzero"`
		Color  Optional[int]    `json:"color,omitzero"`
		Active Optional[bool]   `json:"active,omitzero"`
	}
	p := patch{
		Nick:   Null[string](),
		Color:  Some(0),
		Active: Some(false),
	}
	b.ReportAllocs()
	for b.Loop() {
		_, err := jsonv2.Marshal(p)
		if err != nil {
			b.Fatal(err)
		}
	}
}
