package editor

import (
	"bytes"
	"slices"
)

// Clipboard is the system clipboard. Implementations bound their own
// time: an unavailable clipboard returns an error quickly.
type Clipboard interface {
	Read() ([]byte, error)
	Write([]byte) error
}

// Register is a register's content: one value per selection it was
// taken from.
type Register struct {
	Values   [][]byte
	Linewise bool
	// Block values are the lines of a block (visual block mode), put
	// back as one.
	Block bool
}

// multiline reports whether a value holds a line break.
func (r Register) multiline() bool {
	for _, v := range r.Values {
		if bytes.IndexByte(v, '\n') >= 0 {
			return true
		}
	}
	return false
}

// Joined returns the values joined by newlines.
func (r Register) Joined() []byte { return bytes.Join(r.Values, []byte("\n")) }

// RegisterOp describes an operation storing text, for RegisterPolicy.
type RegisterOp struct {
	Op       *Operator
	Linewise bool
}

// RegisterPolicy names the register an operation writes to when the user
// named none.
type RegisterPolicy func(RegisterOp) rune

// DefaultRegisterPolicy sends yanks and linewise deletes to the unnamed
// register (the clipboard, when there is one) and small deletes and
// changes to "-, so they don't replace what was copied.
func DefaultRegisterPolicy(op RegisterOp) rune {
	if op.Op == OpYank || op.Linewise {
		return '"'
	}
	return '-'
}

// Registers holds the vim registers:
//
//	"      unnamed; backed by the clipboard when one is set
//	+ *    the clipboard (like vim's; a register of their own without one)
//	a–z    named; A–Z appends to a–z
//	0      last yank
//	1–9    deletes and changes of whole or several lines, newest in 1
//	-      last small delete or change
//	_      black hole
//	.      last inserted text (read-only)
//	%      current file name (read-only)
//	:      last command line
//	/      last search pattern
type Registers struct {
	Clipboard Clipboard
	Policy    RegisterPolicy

	regs map[rune]Register
	// clip is what was last written to the clipboard, to recover
	// linewise and per-selection values when it is read back unchanged.
	clip Register
	// last is the register an operation stored into last ("-" after a
	// small delete, "a after "ayy): like vim, the unnamed register reads
	// it, unless the clipboard changed since.
	last rune
}

// Valid reports whether name is a register name.
func (rs *Registers) Valid(name rune) bool {
	return name == '"' || name == '-' || name == '_' || name == '.' || name == '%' || name == ':' || name == '/' ||
		name == '+' || name == '*' || '0' <= name && name <= '9' ||
		'a' <= name && name <= 'z' || 'A' <= name && name <= 'Z'
}

// clipboardName reports whether name is a clipboard register (+ or *).
func clipboardName(name rune) bool { return name == '+' || name == '*' }

// Get returns a register's content. The unnamed register reads the
// clipboard when there is one. If the clipboard fails, err reports it and
// the content last written to the unnamed register is returned instead.
func (rs *Registers) Get(name rune) (Register, error) {
	if 'A' <= name && name <= 'Z' {
		name += 'a' - 'A'
	}
	if name == '*' && rs.Clipboard == nil {
		name = '+'
	}
	if name == '"' && rs.last != 0 && rs.last != '"' {
		r := rs.regs[rs.last]
		if rs.Clipboard == nil {
			return r, nil
		}
		// Something copied elsewhere since then wins.
		if b, err := rs.Clipboard.Read(); err != nil || len(rs.clip.Values) == 0 || bytes.Equal(b, rs.clip.Joined()) {
			return r, nil
		}
	}
	if (name == '"' || clipboardName(name)) && rs.Clipboard != nil {
		b, err := rs.Clipboard.Read()
		if err != nil {
			return rs.clip, err
		}
		if bytes.Equal(b, rs.clip.Joined()) && len(rs.clip.Values) > 0 {
			return rs.clip, nil
		}
		return Register{Values: [][]byte{b}, Linewise: bytes.HasSuffix(b, []byte("\n"))}, nil
	}
	return rs.regs[name], nil
}

// Stored returns what register name holds, without reading the
// clipboard.
func (rs *Registers) Stored(name rune) Register {
	if 'A' <= name && name <= 'Z' {
		name += 'a' - 'A'
	}
	return rs.regs[name]
}

// Set stores r in a register. Uppercase names append; the black hole
// discards. Writes to the unnamed register go to the clipboard when there
// is one; the register keeps its own copy, so a failing clipboard loses
// nothing.
func (rs *Registers) Set(name rune, r Register) error {
	if rs.regs == nil {
		rs.regs = make(map[rune]Register)
	}
	switch {
	case name == '_':
		return nil
	case 'A' <= name && name <= 'Z':
		name += 'a' - 'A'
		old := rs.regs[name]
		if len(old.Values) == len(r.Values) {
			vals := make([][]byte, len(r.Values))
			for i := range vals {
				vals[i] = append(slices.Clone(old.Values[i]), r.Values[i]...)
			}
			r = Register{Values: vals, Linewise: old.Linewise || r.Linewise}
		}
	case (name == '"' || clipboardName(name)) && rs.Clipboard != nil:
		rs.clip = r
		return rs.Clipboard.Write(r.Joined())
	case name == '*':
		name = '+'
	}
	rs.regs[name] = r
	return nil
}

// store saves text taken by op: in the named register, or where the
// policy says. Yanks also go to "0; deletes and changes of whole or
// several lines into no named register also go to "1, shifting "1–"8 to
// "2–"9, as in vim.
func (rs *Registers) store(name rune, op RegisterOp, r Register) error {
	if name == 0 && op.Op != OpYank && (op.Linewise || r.multiline()) {
		if rs.regs == nil {
			rs.regs = make(map[rune]Register)
		}
		for n := '9'; n > '1'; n-- {
			rs.regs[n] = rs.regs[n-1]
		}
		rs.regs['1'] = r
	}
	if name == 0 {
		policy := rs.Policy
		if policy == nil {
			policy = DefaultRegisterPolicy
		}
		name = policy(op)
	}
	if op.Op == OpYank && name != '_' {
		rs.Set('0', r)
	}
	if name != '_' {
		rs.last = name
		switch {
		case 'A' <= name && name <= 'Z':
			rs.last = name + 'a' - 'A'
		case clipboardName(name):
			rs.last = '"' // the clipboard
			if rs.Clipboard == nil {
				rs.last = '+'
			}
		}
	}
	return rs.Set(name, r)
}
