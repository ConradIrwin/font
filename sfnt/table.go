package sfnt

import (
	"bytes"
	"compress/zlib"
	"io"
)

var parsers = map[Tag]tableParser{
	TagHead: parseTableHead,
	TagName: parseTableName,
	TagHhea: parseTableHhea,
	TagOS2:  parseTableOS2,
	TagGpos: parseTableLayout,
	TagGsub: parseTableLayout,
}

// Table is an interface for each section of the font file.
type Table interface {
	Bytes() []byte
	Name() string // Name returns the name of the table.
}

type baseTable Tag

// Name returns the name of the table represented by this tag.
func (b baseTable) Name() string {
	return tableTags[Tag(b).String()]
}

type unparsedTable struct {
	baseTable

	bytes []byte // Uncompress content of this table.
}

type tableParser func(tag Tag, buffer []byte) (Table, error)

func newUnparsedTable(tag Tag, buffer []byte) (Table, error) {
	return &unparsedTable{baseTable(tag), buffer}, nil
}

// readExact copies at most n bytes from r, growing the buffer as data
// arrives instead of pre-allocating n. It returns the same errors as
// io.ReadFull when fewer than n bytes are available.
func readExact(r io.Reader, n uint32) ([]byte, error) {
	if n == 0 {
		return make([]byte, 0), nil
	}

	var b bytes.Buffer
	_, err := io.Copy(&b, io.LimitReader(r, int64(n)))
	if err != nil {
		return nil, err
	}
	buf := b.Bytes()
	if uint64(len(buf)) != uint64(n) {
		if len(buf) == 0 {
			return nil, io.EOF
		}
		return nil, io.ErrUnexpectedEOF
	}
	return buf, nil
}

func (font *Font) parseTable(s *tableSection) (Table, error) {
	var buf []byte

	if s.length != 0 && s.length < s.zLength {
		zbuf := io.NewSectionReader(font.file, int64(s.offset), int64(s.length))
		r, err := zlib.NewReader(zbuf)
		if err != nil {
			return nil, err
		}
		defer r.Close()

		// Don't pre-allocate OrigLength (s.zLength): a corrupt WOFF
		// directory can claim a huge uncompressed size. Grow the buffer
		// as decompressed bytes arrive, but still require exactly
		// s.zLength bytes so valid fonts match the previous io.ReadFull
		// behaviour.
		buf, err = readExact(r, s.zLength)
		if err != nil {
			return nil, err
		}
	} else {
		file := font.file
		if font.collection != nil {
			file = font.collection
		}
		// Same approach for the uncompressed path: s.length comes from
		// WOFF CompLength or the OpenType/TrueType directory and is not
		// checked against the remaining file size before allocation.
		// io.SectionReader uses ReadAt, so the caller's Seek offset is
		// left unchanged, matching the previous file.ReadAt behaviour.
		var err error
		buf, err = readExact(io.NewSectionReader(file, int64(s.offset), int64(s.length)), s.length)
		if err != nil {
			return nil, err
		}
	}

	parser, found := parsers[s.tag]
	if !found {
		parser = newUnparsedTable
	}

	return parser(s.tag, buf)
}
