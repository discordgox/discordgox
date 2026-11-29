// Package option provides generic Optional (2-state) and Nullable (3-state)
// container types designed for Go 1.27 encoding/json/v2 and omitzero semantics.
package option

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
)

// Optional represents a two-state field that may either be omitted (None) or
// explicitly set to a value (Some). Unlike plain Go primitives, Some(0) and
// Some(false) report IsZero() == false so `omitzero` preserves explicit zero values.
type Optional[T any] struct {
	val     T
	present bool
}

// Some constructs an Optional containing v.
func Some[T any](v T) Optional[T] {
	return Optional[T]{val: v, present: true}
}

// None constructs an absent Optional.
func None[T any]() Optional[T] {
	return Optional[T]{}
}

// FromPtr converts a pointer to an Optional (nil -> None, non-nil -> Some(*p)).
func FromPtr[T any](p *T) Optional[T] {
	if p == nil {
		return None[T]()
	}
	return Some(*p)
}

// IsZero reports whether the Optional is absent, enabling encoding/json/v2 omitzero.
func (o Optional[T]) IsZero() bool {
	return !o.present
}

// IsSome reports whether a value is present.
func (o Optional[T]) IsSome() bool {
	return o.present
}

// Unwrap returns the contained value and whether it is present.
func (o Optional[T]) Unwrap() (T, bool) {
	return o.val, o.present
}

// ValueOr returns the contained value if present, or fallback otherwise.
func (o Optional[T]) ValueOr(fallback T) T {
	if !o.present {
		return fallback
	}
	return o.val
}

// Ptr returns a newly allocated pointer to a copy of the value if present, or nil.
func (o Optional[T]) Ptr() *T {
	if !o.present {
		return nil
	}
	v := o.val
	return &v
}

// MarshalJSONTo encodes the Optional into enc, writing null if absent.
func (o Optional[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !o.present {
		return enc.WriteToken(jsontext.Null)
	}
	return jsonv2.MarshalEncode(enc, o.val)
}

// UnmarshalJSONFrom decodes a JSON value into Optional (null -> None, value -> Some).
func (o *Optional[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindNull {
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*o = None[T]()
		return nil
	}
	var v T
	if err := jsonv2.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	*o = Some(v)
	return nil
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (o Optional[T]) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(o)
}

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (o *Optional[T]) UnmarshalJSON(data []byte) error {
	return jsonv2.Unmarshal(data, o)
}

// Nullable represents a three-state PATCH/Edit field:
//   - Undefined: omitted from JSON when tagged with `omitzero`
//   - Null: explicitly serialized as JSON `null` (to clear a field on Discord)
//   - Value(v): explicitly serialized as v
type Nullable[T any] struct {
	val     T
	present bool
	valid   bool
}

// Value constructs a Nullable containing an explicit non-null value.
func Value[T any](v T) Nullable[T] {
	return Nullable[T]{val: v, present: true, valid: true}
}

// Null constructs a Nullable representing an explicit JSON null.
// Its IsZero() method returns false so `omitzero` emits `"field":null`.
func Null[T any]() Nullable[T] {
	return Nullable[T]{present: true, valid: false}
}

// Undefined constructs an unset Nullable that is omitted under `omitzero`.
func Undefined[T any]() Nullable[T] {
	return Nullable[T]{}
}

// NullableFromPtr converts a pointer into a Nullable (nil -> Null, non-nil -> Value(*p)).
func NullableFromPtr[T any](p *T) Nullable[T] {
	if p == nil {
		return Null[T]()
	}
	return Value(*p)
}

// IsZero reports whether the Nullable is Undefined, enabling encoding/json/v2 omitzero
// while preserving explicit Null values.
func (n Nullable[T]) IsZero() bool {
	return !n.present
}

// IsUndefined reports whether no value or null was set.
func (n Nullable[T]) IsUndefined() bool {
	return !n.present
}

// IsNull reports whether the field was explicitly set to JSON null.
func (n Nullable[T]) IsNull() bool {
	return n.present && !n.valid
}

// IsValue reports whether the field holds a non-null value.
func (n Nullable[T]) IsValue() bool {
	return n.present && n.valid
}

// Get returns the non-null value and true if IsValue(), otherwise the zero value and false.
func (n Nullable[T]) Get() (T, bool) {
	if !n.present || !n.valid {
		var zero T
		return zero, false
	}
	return n.val, true
}

// ValueOr returns the non-null value if IsValue(), or fallback otherwise.
func (n Nullable[T]) ValueOr(fallback T) T {
	if !n.present || !n.valid {
		return fallback
	}
	return n.val
}

// MarshalJSONTo encodes the Nullable into enc.
func (n Nullable[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !n.present || !n.valid {
		return enc.WriteToken(jsontext.Null)
	}
	return jsonv2.MarshalEncode(enc, n.val)
}

// UnmarshalJSONFrom decodes a JSON value into Nullable (null -> Null, value -> Value).
func (n *Nullable[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindNull {
		if _, err := dec.ReadToken(); err != nil {
			return err
		}
		*n = Null[T]()
		return nil
	}
	var v T
	if err := jsonv2.UnmarshalDecode(dec, &v); err != nil {
		return err
	}
	*n = Value(v)
	return nil
}

// MarshalJSON implements json.Marshaler for encoding/json v1 callers.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	return jsonv2.Marshal(n)
}

// UnmarshalJSON implements json.Unmarshaler for encoding/json v1 callers.
func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	return jsonv2.Unmarshal(data, n)
}
