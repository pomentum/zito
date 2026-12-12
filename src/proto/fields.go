package proto

import "bytes"

// MaxItems is the most entries read in one list of a message: users of a room, rooms, recommendations.
const MaxItems = 100000

// msg writes a message of a code: the fields come from fill.
func msg(code uint32, fill func(w *writer)) []byte {
	var w writer
	w.u32(code)
	if fill != nil {
		fill(&w)
	}
	return Pack(w.Bytes())
}

// head starts reading a message of a code, from a message without its length.
func head(payload []byte, code uint32) (*reader, error) {
	r := &reader{r: bytes.NewReader(payload)}
	got := r.u32()
	if r.err != nil {
		return nil, r.err
	}
	if got != code {
		return nil, codeError(code, got)
	}
	return r, nil
}

func (r *reader) i32() int32 { return int32(r.u32()) }

// count reads the number of entries of a list. A number past MaxItems is ErrLarge. A list is read entry by entry and never allocated from
// its count, so a count with nothing after it holds nothing.
func (r *reader) count() int {
	n := r.u32()
	if r.err != nil {
		return 0
	}
	if n > MaxItems {
		r.err = ErrLarge
		return 0
	}
	return int(n)
}

// strs reads a list of strings.
func (r *reader) strs() []string {
	n := r.count()
	var out []string
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, r.str())
	}
	return out
}

// u32s reads a list of numbers.
func (r *reader) u32s() []uint32 {
	n := r.count()
	var out []uint32
	for i := 0; i < n && r.err == nil; i++ {
		out = append(out, r.u32())
	}
	return out
}

// left says how many bytes are still to read, or -1 when the reader cannot say.
func (r *reader) left() int {
	if l, ok := r.r.(interface{ Len() int }); ok {
		return l.Len()
	}
	return -1
}

func (w *writer) strs(list []string) {
	w.u32(uint32(len(list)))
	for _, s := range list {
		w.str(s)
	}
}
