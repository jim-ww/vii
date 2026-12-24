package editor

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Input is input delivered to the editor by the terminal shell.
type Input interface{ input() }

// Key is a key press. Printable keys have Code KeyRune and the character
// in Rune; Shift is folded into Rune for them ("A", not Shift+"a").
type Key struct {
	Code KeyCode
	Rune rune
	Mods Mod
}

// Paste is text pasted by the terminal (bracketed paste). It is inserted
// literally, bypassing key mappings.
type Paste struct{ Text string }

// Focus reports that the terminal gained (In) or lost focus.
type Focus struct{ In bool }

// Resize reports a new screen size in cells.
type Resize struct{ Width, Height int }

func (Key) input()    {}
func (Paste) input()  {}
func (Focus) input()  {}
func (Resize) input() {}

// KeyCode identifies a key.
type KeyCode uint16

const (
	KeyRune KeyCode = iota
	KeyEnter
	KeyEsc
	KeyBackspace
	KeyTab
	KeyDelete
	KeyInsert
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPageUp
	KeyPageDown
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
)

// Mod is a set of modifier keys.
type Mod uint8

const (
	ModShift Mod = 1 << iota
	ModCtrl
	ModAlt
	ModSuper
)

var keyNames = map[KeyCode]string{
	KeyEnter: "CR", KeyEsc: "Esc", KeyBackspace: "BS", KeyTab: "Tab",
	KeyDelete: "Del", KeyInsert: "Insert", KeyUp: "Up", KeyDown: "Down",
	KeyLeft: "Left", KeyRight: "Right", KeyHome: "Home", KeyEnd: "End",
	KeyPageUp: "PageUp", KeyPageDown: "PageDown",
}

func init() {
	for i := range 12 {
		keyNames[KeyF1+KeyCode(i)] = fmt.Sprintf("F%d", i+1)
	}
}

// String returns the key in vim notation: "a", "<C-w>", "<Esc>", "<lt>".
func (k Key) String() string {
	var name string
	switch {
	case k.Code != KeyRune:
		name = keyNames[k.Code]
	case k.Rune == ' ':
		name = "Space"
	case k.Rune == '<':
		name = "lt"
	case k.Mods == 0:
		return string(k.Rune)
	default:
		name = string(k.Rune)
	}
	var mods strings.Builder
	for _, m := range []struct {
		m Mod
		s string
	}{{ModCtrl, "C-"}, {ModAlt, "M-"}, {ModShift, "S-"}, {ModSuper, "D-"}} {
		if k.Mods&m.m != 0 {
			mods.WriteString(m.s)
		}
	}
	return "<" + mods.String() + name + ">"
}

// ParseKeys parses vim key notation ("dd", "<C-w>v", "<Space>f") into
// keys.
func ParseKeys(s string) ([]Key, error) {
	var keys []Key
	for len(s) > 0 {
		if s[0] == '<' {
			if end := strings.IndexByte(s, '>'); end > 1 {
				k, err := parseSpecial(s[1:end])
				if err != nil {
					return nil, err
				}
				keys = append(keys, k)
				s = s[end+1:]
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(s) // an invalid byte is one key
		keys = append(keys, Key{Code: KeyRune, Rune: r})
		s = s[size:]
	}
	return keys, nil
}

func parseSpecial(s string) (Key, error) {
	var mods Mod
	for len(s) > 2 && s[1] == '-' {
		switch s[0] {
		case 'C', 'c':
			mods |= ModCtrl
		case 'M', 'm', 'A', 'a':
			mods |= ModAlt
		case 'S', 's':
			mods |= ModShift
		case 'D', 'd':
			mods |= ModSuper
		default:
			return Key{}, fmt.Errorf("unknown modifier in <%s>", s)
		}
		s = s[2:]
	}
	switch strings.ToLower(s) {
	case "space":
		return Key{Code: KeyRune, Rune: ' ', Mods: mods}, nil
	case "lt":
		return Key{Code: KeyRune, Rune: '<', Mods: mods}, nil
	case "cr", "enter", "return":
		return Key{Code: KeyEnter, Mods: mods}, nil
	case "esc":
		return Key{Code: KeyEsc, Mods: mods}, nil
	case "bs":
		return Key{Code: KeyBackspace, Mods: mods}, nil
	}
	for code, name := range keyNames {
		if strings.EqualFold(name, s) {
			return Key{Code: code, Mods: mods}, nil
		}
	}
	if r := []rune(s); len(r) == 1 {
		return Key{Code: KeyRune, Rune: r[0], Mods: mods}, nil
	}
	return Key{}, fmt.Errorf("unknown key <%s>", s)
}
