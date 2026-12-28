package server

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"math"
	"time"
)

// A ZIP archive that is written while it is sent. The files are stored as they are, so the length is known before the
// first byte and nothing has to be kept anywhere. archive/zip can do neither: it does not tell the length, and it leaves
// out the 64 bit mark in front of large files whose checksum is not known yet.

type zipEntry struct {
	name     string // with slashes, a folder ends in one
	id       string // of the file, empty for a folder
	size     int64
	modified int64
}

const (
	big16 = math.MaxUint16
	big32 = math.MaxUint32
)

type zipWriter struct {
	out io.Writer // nil: only count
	n   int64
	err error
}

func (z *zipWriter) Write(p []byte) (int, error) {
	if z.err != nil {
		return 0, z.err
	}
	n := len(p)
	if z.out != nil {
		n, z.err = z.out.Write(p)
	}
	z.n += int64(n)
	return n, z.err
}

func (z *zipWriter) put(values ...any) {
	b := make([]byte, 0, 64)
	for _, v := range values {
		switch v := v.(type) {
		case uint16:
			b = binary.LittleEndian.AppendUint16(b, v)
		case uint32:
			b = binary.LittleEndian.AppendUint32(b, v)
		case uint64:
			b = binary.LittleEndian.AppendUint64(b, v)
		case string:
			b = append(b, v...)
		}
	}
	z.Write(b)
}

func dosTime(t time.Time) (clock, date uint16) {
	if t = t.UTC(); t.Year() < 1980 {
		return 0, 1<<5 | 1
	}
	return uint16(t.Hour()<<11 | t.Minute()<<5 | t.Second()/2), uint16((t.Year()-1980)<<9 | int(t.Month())<<5 | t.Day())
}

// writeZip returns the length of the archive. Without out it only works it out, by the same steps.
func writeZip(out io.Writer, entries []zipEntry, open func(zipEntry) (io.ReadCloser, error)) (int64, error) {
	z := &zipWriter{out: out}
	type place struct {
		at  int64
		crc uint32
	}
	places := make([]place, len(entries))
	const utf8 = 1 << 11
	var buf []byte
	if out != nil {
		buf = make([]byte, piece)
	}
	for i, e := range entries {
		places[i].at = z.n
		clock, date := dosTime(time.Unix(e.modified, 0))
		version, flags, size32, extra := uint16(20), uint16(utf8), uint32(0), uint16(9)
		large := e.size >= big32
		if e.id != "" {
			flags |= 1 << 3 // the checksum comes behind the file
		}
		if large {
			version, size32, extra = 45, big32, extra+20
		}
		z.put(uint32(0x04034b50), version, flags, uint16(0), clock, date, uint32(0), size32, size32, uint16(len(e.name)), extra, e.name)
		if large {
			z.put(uint16(1), uint16(16), uint64(0), uint64(0))
		}
		z.put(uint16(0x5455), uint16(5), "\x01", uint32(e.modified))
		if e.id == "" {
			continue
		}
		if out == nil {
			z.n += e.size
		} else {
			if z.err != nil {
				return z.n, z.err
			}
			f, err := open(e)
			if err != nil {
				return z.n, err
			}
			sum := crc32.NewIEEE()
			n, err := io.CopyBuffer(struct{ io.Writer }{z}, io.TeeReader(io.LimitReader(f, e.size), sum), buf)
			f.Close()
			if err != nil {
				return z.n, err
			}
			if n != e.size {
				return z.n, errors.New("file is shorter than expected")
			}
			places[i].crc = sum.Sum32()
		}
		if large {
			z.put(uint32(0x08074b50), places[i].crc, uint64(e.size), uint64(e.size))
		} else {
			z.put(uint32(0x08074b50), places[i].crc, uint32(e.size), uint32(e.size))
		}
	}
	start := z.n
	for i, e := range entries {
		p := places[i]
		clock, date := dosTime(time.Unix(e.modified, 0))
		version, flags, size32, at32 := uint16(20), uint16(utf8), uint32(e.size), uint32(p.at)
		mode := uint32(0o100644) << 16
		if e.id == "" {
			mode = uint32(0o40755)<<16 | 0x10
		} else {
			flags |= 1 << 3
		}
		var wide []any
		if e.size >= big32 {
			size32 = big32
			wide = append(wide, uint64(e.size), uint64(e.size))
		}
		if p.at >= big32 {
			at32 = big32
			wide = append(wide, uint64(p.at))
		}
		extra := uint16(9)
		if len(wide) > 0 {
			version, extra = 45, extra+4+uint16(8*len(wide))
		}
		z.put(uint32(0x02014b50), uint16(3<<8|45), version, flags, uint16(0), clock, date, p.crc, size32, size32,
			uint16(len(e.name)), extra, uint16(0), uint16(0), uint16(0), mode, at32, e.name)
		if len(wide) > 0 {
			z.put(append([]any{uint16(1), uint16(8 * len(wide))}, wide...)...)
		}
		z.put(uint16(0x5455), uint16(5), "\x01", uint32(e.modified))
	}
	length, count := z.n-start, len(entries)
	count16, length32, start32 := uint16(min(count, big16)), uint32(min(length, big32)), uint32(min(start, big32))
	if count >= big16 || length >= big32 || start >= big32 {
		end := z.n
		z.put(uint32(0x06064b50), uint64(44), uint16(3<<8|45), uint16(45), uint32(0), uint32(0), uint64(count), uint64(count), uint64(length), uint64(start))
		z.put(uint32(0x07064b50), uint32(0), uint64(end), uint32(1))
	}
	z.put(uint32(0x06054b50), uint16(0), uint16(0), count16, count16, length32, start32, uint16(0))
	return z.n, z.err
}
