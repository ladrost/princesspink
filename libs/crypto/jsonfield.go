// SPDX-License-Identifier: BSD-3-Clause

package crypto

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// JSONEnvelopeKey is the reserved JSON object key wrapping a base64url-encoded
// ppenc1 binary ciphertext inside Tier 3 field-encrypted PostgreSQL JSONB
// documents (ADR-0024 §3.2): {"_ppenc": "<base64url-no-pad(ppenc1)>"}.
const JSONEnvelopeKey = "_ppenc"

// NormalizeJSONPointer converts a JSON Pointer (RFC 6901, for example
// "/gm_private_notes" or "/nested/contact_email") or a dotted JSONPath
// expression (for example "$.gm_private_notes" or "$.nested.contact_email")
// into a canonical RFC 6901 JSON Pointer string.
//
// Empty paths, root-only pointers ("" or "$" or "/"), empty path segments,
// invalid RFC 6901 escape sequences, and forbidden AAD characters ('|' or ASCII
// control bytes) are rejected with [ErrInvalidJSONPath].
func NormalizeJSONPointer(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("json path must not be empty: %w", ErrInvalidJSONPath)
	}
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c == '|' || c < 0x20 || c == 0x7f {
			return "", fmt.Errorf("json path contains forbidden character %q: %w", c, ErrInvalidJSONPath)
		}
	}

	if strings.HasPrefix(path, "$") {
		if !strings.HasPrefix(path, "$.") {
			return "", fmt.Errorf("jsonpath %q must start with '$.' and target a nested field: %w", path, ErrInvalidJSONPath)
		}
		rest := path[2:]
		if rest == "" {
			return "", fmt.Errorf("jsonpath %q has empty field segment: %w", path, ErrInvalidJSONPath)
		}
		segments := strings.Split(rest, ".")
		var b strings.Builder
		for _, seg := range segments {
			if seg == "" {
				return "", fmt.Errorf("jsonpath %q contains empty segment: %w", path, ErrInvalidJSONPath)
			}
			b.WriteByte('/')
			b.WriteString(escapeJSONPointerToken(seg))
		}
		return b.String(), nil
	}

	if !strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("json pointer %q must start with '/' or '$.': %w", path, ErrInvalidJSONPath)
	}
	tokens, err := splitJSONPointer(path)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, tok := range tokens {
		b.WriteByte('/')
		b.WriteString(escapeJSONPointerToken(tok))
	}
	return b.String(), nil
}

func escapeJSONPointerToken(tok string) string {
	tok = strings.ReplaceAll(tok, "~", "~0")
	tok = strings.ReplaceAll(tok, "/", "~1")
	return tok
}

func splitJSONPointer(ptr string) ([]string, error) {
	if len(ptr) <= 1 || ptr[0] != '/' {
		return nil, fmt.Errorf("json pointer %q must target a nested field: %w", ptr, ErrInvalidJSONPath)
	}
	rawParts := strings.Split(ptr[1:], "/")
	tokens := make([]string, len(rawParts))
	for i, part := range rawParts {
		if part == "" {
			return nil, fmt.Errorf("json pointer %q contains empty segment: %w", ptr, ErrInvalidJSONPath)
		}
		unescaped, err := unescapeJSONPointerToken(part)
		if err != nil {
			return nil, err
		}
		tokens[i] = unescaped
	}
	return tokens, nil
}

func unescapeJSONPointerToken(part string) (string, error) {
	if !strings.ContainsRune(part, '~') {
		return part, nil
	}
	var b strings.Builder
	b.Grow(len(part))
	for i := 0; i < len(part); i++ {
		if part[i] != '~' {
			b.WriteByte(part[i])
			continue
		}
		if i+1 >= len(part) {
			return "", fmt.Errorf("truncated escape in json pointer token %q: %w", part, ErrInvalidJSONPath)
		}
		switch part[i+1] {
		case '0':
			b.WriteByte('~')
		case '1':
			b.WriteByte('/')
		default:
			return "", fmt.Errorf("invalid escape ~%c in json pointer token %q: %w", part[i+1], part, ErrInvalidJSONPath)
		}
		i++
	}
	return b.String(), nil
}

// IsSealedJSONField reports whether raw is a JSON object containing strictly
// the single reserved [JSONEnvelopeKey] ("_ppenc") string field.
func IsSealedJSONField(raw json.RawMessage) bool {
	_, err := extractJSONEnvelopeString(raw)
	return err == nil
}

// SealJSONField encrypts value into a Tier 3 JSONB sentinel object
// {"_ppenc": "<base64url(ppenc1)>"} bound to baseAAD and the canonical JSON
// Pointer derived from jsonPointer (ADR-0024 §3.2).
//
// If value is a [json.RawMessage], its JSON bytes are validated and sealed
// verbatim without double-encoding; any other value is marshaled with
// [json.Marshal].
func SealJSONField(ctx context.Context, ring *KeyRing, baseAAD AAD, jsonPointer string, value any) (json.RawMessage, error) {
	if ring == nil {
		return nil, fmt.Errorf("key ring is nil: %w", ErrInvalidKeyRing)
	}
	normPtr, err := NormalizeJSONPointer(jsonPointer)
	if err != nil {
		return nil, err
	}

	var plainJSON []byte
	switch v := value.(type) {
	case json.RawMessage:
		if !json.Valid(v) {
			return nil, fmt.Errorf("json field value is not valid json: %w", ErrInvalidEnvelope)
		}
		plainJSON = v
	default:
		plainJSON, err = json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("marshal json field %s: %w", normPtr, err)
		}
	}

	fieldAAD := baseAAD.WithJSONPointer(normPtr)
	sealed, err := ring.Seal(ctx, fieldAAD, plainJSON)
	if err != nil {
		return nil, err
	}

	encoded := base64.RawURLEncoding.EncodeToString(sealed)
	wrapper, err := json.Marshal(map[string]string{JSONEnvelopeKey: encoded})
	if err != nil {
		return nil, fmt.Errorf("marshal _ppenc wrapper: %w", err)
	}
	return json.RawMessage(wrapper), nil
}

// OpenJSONField validates and decrypts a Tier 3 JSONB sentinel object
// {"_ppenc": "<base64url(ppenc1)>"} bound to baseAAD and jsonPointer, then
// decodes the plaintext JSON value into dst (ADR-0024 §3.2).
//
// Transplanting a sealed JSON field between different JSON pointers, rows,
// columns, or tables fails AEAD verification with [ErrCiphertextTampered].
// If dst is a *json.RawMessage, the decrypted JSON bytes are copied directly;
// if dst is nil, OpenJSONField authenticates the ciphertext without decoding.
func OpenJSONField(ctx context.Context, ring *KeyRing, baseAAD AAD, jsonPointer string, wrapped json.RawMessage, dst any) error {
	if ring == nil {
		return fmt.Errorf("key ring is nil: %w", ErrInvalidKeyRing)
	}
	normPtr, err := NormalizeJSONPointer(jsonPointer)
	if err != nil {
		return err
	}

	encoded, err := extractJSONEnvelopeString(wrapped)
	if err != nil {
		return err
	}
	rawCiphertext, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil {
		return fmt.Errorf("decode _ppenc base64url: %w", ErrInvalidEnvelope)
	}

	fieldAAD := baseAAD.WithJSONPointer(normPtr)
	plainJSON, err := ring.Open(ctx, fieldAAD, rawCiphertext)
	if err != nil {
		return err
	}
	if !json.Valid(plainJSON) {
		return fmt.Errorf("decrypted json field is invalid json: %w", ErrInvalidEnvelope)
	}
	if dst == nil {
		return nil
	}
	if rawDst, ok := dst.(*json.RawMessage); ok {
		cp := make([]byte, len(plainJSON))
		copy(cp, plainJSON)
		*rawDst = json.RawMessage(cp)
		return nil
	}
	if err = json.Unmarshal(plainJSON, dst); err != nil {
		return fmt.Errorf("unmarshal decrypted json field %s: %w", normPtr, err)
	}
	return nil
}

// SealJSONDocument encrypts each specified nested field inside a JSONB object
// document in place as {"_ppenc": "<base64url(ppenc1)>"} while leaving all
// other non-sensitive structural keys intact for PostgreSQL 19 SQL/JSON CHECK
// constraints and operational queries (ADR-0024 §3.2).
//
// Every pointer in jsonPointers must exist inside doc; missing paths return
// [ErrInvalidJSONPath] so typos never leave sensitive fields unencrypted.
func SealJSONDocument(ctx context.Context, ring *KeyRing, baseAAD AAD, doc []byte, jsonPointers ...string) ([]byte, error) {
	if ring == nil {
		return nil, fmt.Errorf("key ring is nil: %w", ErrInvalidKeyRing)
	}
	root, err := decodeJSONObject(doc)
	if err != nil {
		return nil, err
	}

	for _, rawPtr := range jsonPointers {
		normPtr, normErr := NormalizeJSONPointer(rawPtr)
		if normErr != nil {
			return nil, normErr
		}
		tokens, splitErr := splitJSONPointer(normPtr)
		if splitErr != nil {
			return nil, splitErr
		}
		parent, leafKey, val, navErr := navigateJSONField(root, tokens)
		if navErr != nil {
			return nil, navErr
		}
		sealed, sealErr := SealJSONField(ctx, ring, baseAAD, normPtr, val)
		if sealErr != nil {
			return nil, sealErr
		}
		parent[leafKey] = sealed
	}

	out, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("marshal sealed json document: %w", err)
	}
	return out, nil
}

// OpenJSONDocument decrypts each specified {"_ppenc": "..."} nested field
// inside a Tier 3 JSONB document in place, verifying every field's exact JSON
// Pointer AAD binding (ADR-0024 §3.2).
func OpenJSONDocument(ctx context.Context, ring *KeyRing, baseAAD AAD, doc []byte, jsonPointers ...string) ([]byte, error) {
	if ring == nil {
		return nil, fmt.Errorf("key ring is nil: %w", ErrInvalidKeyRing)
	}
	root, err := decodeJSONObject(doc)
	if err != nil {
		return nil, err
	}

	for _, rawPtr := range jsonPointers {
		normPtr, normErr := NormalizeJSONPointer(rawPtr)
		if normErr != nil {
			return nil, normErr
		}
		tokens, splitErr := splitJSONPointer(normPtr)
		if splitErr != nil {
			return nil, splitErr
		}
		parent, leafKey, val, navErr := navigateJSONField(root, tokens)
		if navErr != nil {
			return nil, navErr
		}
		wrappedBytes, marshalErr := json.Marshal(val)
		if marshalErr != nil {
			return nil, fmt.Errorf("marshal wrapped json field %s: %w", normPtr, ErrInvalidEnvelope)
		}
		var plainRaw json.RawMessage
		if openErr := OpenJSONField(ctx, ring, baseAAD, normPtr, json.RawMessage(wrappedBytes), &plainRaw); openErr != nil {
			return nil, openErr
		}
		parent[leafKey] = plainRaw
	}

	out, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("marshal opened json document: %w", err)
	}
	return out, nil
}

func extractJSONEnvelopeString(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", fmt.Errorf("empty json field envelope: %w", ErrInvalidEnvelope)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	var obj map[string]any
	if err := dec.Decode(&obj); err != nil {
		return "", fmt.Errorf("decode json field envelope: %w", ErrInvalidEnvelope)
	}
	if err := ensureEOF(dec); err != nil {
		return "", err
	}
	if len(obj) != 1 {
		return "", fmt.Errorf("json field envelope must contain exactly one key %q: %w", JSONEnvelopeKey, ErrInvalidEnvelope)
	}
	val, ok := obj[JSONEnvelopeKey]
	if !ok {
		return "", fmt.Errorf("json field envelope missing key %q: %w", JSONEnvelopeKey, ErrInvalidEnvelope)
	}
	encStr, ok := val.(string)
	if !ok || encStr == "" {
		return "", fmt.Errorf("json field envelope key %q must be a non-empty string: %w", JSONEnvelopeKey, ErrInvalidEnvelope)
	}
	return encStr, nil
}

func decodeJSONObject(doc []byte) (map[string]any, error) {
	if len(bytes.TrimSpace(doc)) == 0 {
		return nil, fmt.Errorf("empty json document: %w", ErrInvalidEnvelope)
	}
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()

	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("decode json document: %w", ErrInvalidEnvelope)
	}
	if root == nil {
		return nil, fmt.Errorf("json document must be a json object: %w", ErrInvalidEnvelope)
	}
	if err := ensureEOF(dec); err != nil {
		return nil, err
	}
	return root, nil
}

func ensureEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("unexpected trailing json data: %w", ErrInvalidEnvelope)
	}
	return nil
}

func navigateJSONField(root map[string]any, tokens []string) (map[string]any, string, any, error) {
	curr := root
	for i := 0; i < len(tokens)-1; i++ {
		next, ok := curr[tokens[i]]
		if !ok {
			return nil, "", nil, fmt.Errorf("json object key %q not found: %w", tokens[i], ErrInvalidJSONPath)
		}
		nextMap, ok := next.(map[string]any)
		if !ok {
			return nil, "", nil, fmt.Errorf("json key %q is not an object: %w", tokens[i], ErrInvalidJSONPath)
		}
		curr = nextMap
	}
	leafKey := tokens[len(tokens)-1]
	val, ok := curr[leafKey]
	if !ok {
		return nil, "", nil, fmt.Errorf("json leaf key %q not found: %w", leafKey, ErrInvalidJSONPath)
	}
	return curr, leafKey, val, nil
}
