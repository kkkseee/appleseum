package applekit

import "testing"

func TestParseAppStoreId(t *testing.T) {
	for _, tc := range []struct {
		input string
		id    int64
		ok    bool
	}{
		{"123456789", 123_456_789, true},
		{"https://apps.apple.com/ru/app/example/id123456789", 123_456_789, true},
		{"https://apps.apple.com/app/id123456789/", 123_456_789, true},
		{"https://apps.apple.com/us/app/example/id123456789?mt=8", 123_456_789, true},
		{"https://itunes.apple.com/app/id42?mt=12", 42, true},
		{"https://apps.apple.com/app?mt=8&id=777", 777, true},
		{"http://apps.apple.com/app/id123", 0, false},
		{"https://evil.example/app/id123", 0, false},
		{"https://apps.apple.com/app/123", 0, false},
		{"https://apps.apple.com/app/name-id123", 0, false},
		{"https://user@apps.apple.com/app/id123", 0, false},
		{"https://apps.apple.com/app/id0", 0, false},
		{"0123", 0, false},
		{"abc", 0, false},
		{"", 0, false},
	} {
		id, ok := ParseAppStoreId(tc.input)
		if id != tc.id || ok != tc.ok {
			t.Errorf("ParseAppStoreId(%q) = %d, %v; want %d, %v", tc.input, id, ok, tc.id, tc.ok)
		}
	}
}
