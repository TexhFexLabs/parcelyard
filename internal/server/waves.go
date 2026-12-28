package server

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"
)

// How loud a recording is over its length, as a few numbers for the player to draw. They are made and kept like the
// small pictures, take turns with them, and vanish with the file. Nothing is decoded: a WAV file holds the samples
// themselves, of which some are enough, and every frame of an MP3 says in its header how loud it is. Other formats would
// need a decoder, they have none.

const (
	waveBars   = 200
	waveEnding = ".wave"
	waveTime   = 15 * time.Second
	waveMP3    = 512 << 20 // the frames have to be read one after the other
)

var errNoWave = &apiError{status: 404, Code: "no_wave", Message: "There is no waveform for this file."}

func hasWave(name string) bool {
	return slices.Contains([]string{".wav", ".mp3"}, strings.ToLower(path.Ext(name)))
}

func (s *Server) wavePath(id string) string { return s.thumbPath(id) + waveEnding }

func (s *Server) waveFile(w http.ResponseWriter, r *http.Request) error {
	f, err := s.store.File(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.sendWave(w, r, f.ID, f.Name)
}

// sendWave answers with one byte for every bar. Whoever may see the file may see this.
func (s *Server) sendWave(w http.ResponseWriter, r *http.Request, id, name string) error {
	if !hasWave(name) {
		return errNoWave
	}
	f, info, err := s.drawn(w, r, sketch{id, s.wavePath(id), waveform})
	if err != nil {
		return err
	}
	defer f.Close()
	if info.Size() != waveBars {
		return errNoWave
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	return sendDrawn(w, r, f, info, "w-"+id)
}

// waveform reads the loudness out of a recording.
func waveform(src io.ReadSeeker) (bars []byte, err error) {
	var disk error
	defer func() {
		if v := recover(); v != nil {
			bars, err = nil, fmt.Errorf("Absturz beim Lesen: %v", v)
		}
		if disk != nil {
			bars, err = nil, fmt.Errorf("%w: %w", errDisk, disk)
		}
	}()
	size, err := src.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = src.Seek(0, io.SeekStart)
	}
	if err != nil {
		disk = err
		return nil, err
	}
	in := &patient{src, time.Now().Add(waveTime), &disk}
	r := bufio.NewReaderSize(in, 64<<10)
	head, _ := r.Peek(12)
	if len(head) < 12 {
		return nil, errors.New("recording is empty")
	}
	var e envelope
	if form := string(head[:4]); (form == "RIFF" || form == "RF64") && string(head[8:]) == "WAVE" {
		if err := lookAtWAV(src, in, r, size, &e); err != nil {
			return nil, err
		}
	} else if size > waveMP3 {
		return nil, errors.New("recording is too long")
	} else if err := lookAtMP3(r, &e); err != nil {
		return nil, err
	}
	return e.bars()
}

// envelope gathers any number of measurements in little memory: when it is full, two neighbours become one.
type envelope struct {
	power float64 // turns the mean of the measurements into a level

	done []float64
	sum  float64
	n    int // measurements in sum
	per  int // and in each of done
}

const envelopeMax = 4096

func (e *envelope) add(x float64) {
	if e.per == 0 {
		e.per = 1
	}
	e.sum += x
	if e.n++; e.n < e.per {
		return
	}
	e.done = append(e.done, e.sum/float64(e.n))
	e.sum, e.n = 0, 0
	if len(e.done) == envelopeMax {
		for i := range envelopeMax / 2 {
			e.done[i] = (e.done[2*i] + e.done[2*i+1]) / 2
		}
		e.done, e.per = e.done[:envelopeMax/2], e.per*2
	}
}

// bars spreads what was gathered over all bars. The loudest ones are full, whatever the level of the recording.
func (e *envelope) bars() ([]byte, error) {
	if e.n > 0 {
		e.done = append(e.done, e.sum/float64(e.n))
	}
	if len(e.done) == 0 {
		return nil, errors.New("no sound found")
	}
	loud := make([]float64, waveBars)
	for i := range loud {
		from := i * len(e.done) / waveBars
		to := max(from+1, (i+1)*len(e.done)/waveBars)
		for _, x := range e.done[from:to] {
			loud[i] += x / float64(to-from)
		}
		loud[i] = math.Pow(loud[i], e.power)
	}
	// A single crack must not make everything else look silent.
	most := slices.Sorted(slices.Values(loud))[waveBars-1-waveBars/50]
	out := make([]byte, waveBars)
	if most > 0 {
		for i, x := range loud {
			out[i] = byte(math.Round(255 * math.Pow(min(1, x/most), 0.8)))
		}
	}
	return out, nil
}

// ─── WAV ────────────────────────────────────────────────────────────

const (
	wavLooks = 2000    // places at which the samples are looked at
	wavLook  = 8 << 10 // bytes at each of them, so even a very long recording costs no more than 16 MB
)

// lookAtWAV reads the list of parts with r. The samples it then takes from in, wherever src stands.
func lookAtWAV(src io.Seeker, in io.Reader, r *bufio.Reader, size int64, e *envelope) error {
	r.Discard(12)
	at := int64(12)
	var kind, channels, bits, block int
	for range 1000 {
		var head [8]byte
		if _, err := io.ReadFull(r, head[:]); err != nil {
			return errors.New("WAV without sound")
		}
		at += 8
		length := int64(binary.LittleEndian.Uint32(head[4:]))
		switch string(head[:4]) {
		case "fmt ":
			if length < 16 || length > 1<<10 {
				return errors.New("WAV ohne Angaben zum Format")
			}
			f := make([]byte, length)
			if _, err := io.ReadFull(r, f); err != nil {
				return err
			}
			at += length
			le := binary.LittleEndian
			kind, channels, block, bits = int(le.Uint16(f)), int(le.Uint16(f[2:])), int(le.Uint16(f[12:])), int(le.Uint16(f[14:]))
			if kind == 0xFFFE && length >= 26 { // the real one stands further behind
				kind = int(le.Uint16(f[24:]))
			}
			if length&1 == 1 {
				r.Discard(1)
				at++
			}
		case "data":
			value := sampleOf(kind, bits)
			if value == nil || channels == 0 || block != channels*bits/8 {
				return errors.New("WAV in unbekanntem Format")
			}
			// A recorder that was cut off, and one that writes more than 4 GB, leave no useful length.
			if rest := size - at; length == 0 || length > rest || length == math.MaxUint32 {
				length = rest
			}
			return listen(src, in, at, length/int64(block), block, bits/8, value, e)
		default:
			length += length & 1
			if at += length; at > size {
				return errors.New("WAV without sound")
			}
			if n, err := r.Discard(int(length)); err != nil || int64(n) != length {
				return errors.New("WAV without sound")
			}
		}
	}
	return errors.New("WAV with too many parts")
}

func sampleOf(kind, bits int) func([]byte) float64 {
	le := binary.LittleEndian
	switch {
	case kind == 1 && bits == 8:
		return func(b []byte) float64 { return (float64(b[0]) - 128) / 128 }
	case kind == 1 && bits == 16:
		return func(b []byte) float64 { return float64(int16(le.Uint16(b))) / (1 << 15) }
	case kind == 1 && bits == 24:
		return func(b []byte) float64 {
			return float64(int32(uint32(b[0])<<8|uint32(b[1])<<16|uint32(b[2])<<24)) / (1 << 31)
		}
	case kind == 1 && bits == 32:
		return func(b []byte) float64 { return float64(int32(le.Uint32(b))) / (1 << 31) }
	case kind == 3 && bits == 32:
		return func(b []byte) float64 { return float64(math.Float32frombits(le.Uint32(b))) }
	case kind == 3 && bits == 64:
		return func(b []byte) float64 { return math.Float64frombits(le.Uint64(b)) }
	}
	return nil
}

func listen(src io.Seeker, in io.Reader, from, count int64, block, width int, value func([]byte) float64, e *envelope) error {
	if count <= 0 {
		return errors.New("WAV without sound")
	}
	e.power = 0.5
	looks := min(wavLooks, count)
	buf := make([]byte, max(1, wavLook/block)*block)
	for i := range looks {
		// Dividing first keeps the product small, whatever the header claims.
		start, end := count/looks*i+count%looks*i/looks, count/looks*(i+1)+count%looks*(i+1)/looks
		if _, err := src.Seek(from+start*int64(block), io.SeekStart); err != nil {
			return err
		}
		part := buf[:min(int64(len(buf)), (end-start)*int64(block))]
		if _, err := io.ReadFull(in, part); err != nil {
			return err
		}
		sum := 0.0
		for ; len(part) >= width; part = part[width:] {
			if v := value(part); v >= -8 && v <= 8 { // floats may hold anything, also what is no number
				sum += v * v
			}
		}
		e.add(sum / float64(min(int64(len(buf)/width), (end-start)*int64(block/width))))
	}
	return nil
}

// ─── MP3 ────────────────────────────────────────────────────────────

var (
	mp3Rates1 = [16]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0} // kbit/s, MPEG 1 layer III
	mp3Rates2 = [16]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}     // MPEG 2 and 2.5
	mp3Hertz  = [4]int{44100, 48000, 32000, 0}
)

type mp3Frame struct {
	length   int // of the whole frame in bytes
	first    bool
	channels int
	skip     int // bytes before the side information
}

func parseMP3(b []byte) (f mp3Frame, good bool) {
	if b[0] != 0xFF || b[1]&0xE0 != 0xE0 || b[1]>>1&3 != 1 {
		return f, false
	}
	version := b[1] >> 3 & 3 // 0: 2.5, 2: 2, 3: 1
	hertz := mp3Hertz[b[2]>>2&3]
	if version == 1 || hertz == 0 {
		return f, false
	}
	pad := int(b[2] >> 1 & 1)
	if f.first = version == 3; f.first {
		f.length = 144000*mp3Rates1[b[2]>>4]/hertz + pad
	} else {
		if hertz /= 2; version == 0 {
			hertz /= 2
		}
		f.length = 72000*mp3Rates2[b[2]>>4]/hertz + pad
	}
	f.channels, f.skip = 2, 4
	if b[3]>>6 == 3 {
		f.channels = 1
	}
	if b[1]&1 == 0 { // a checksum
		f.skip = 6
	}
	return f, f.length > f.skip+32
}

const mp3Few = 8 // fewer frames than this are no recording but chance

func lookAtMP3(r *bufio.Reader, e *envelope) error {
	if head, _ := r.Peek(10); len(head) == 10 && string(head[:3]) == "ID3" {
		size := int(head[6]&0x7F)<<21 | int(head[7]&0x7F)<<14 | int(head[8]&0x7F)<<7 | int(head[9]&0x7F)
		if _, err := r.Discard(10 + size); err != nil {
			return errors.New("MP3 without sound")
		}
	}
	e.power = 2
	frames, strange := 0, 0
	inside := false // the last frame ended here
	var err error
	for strange < 1<<20 || strange < frames*400 {
		var head, whole []byte
		if head, err = r.Peek(4); err != nil {
			break
		}
		f, good := parseMP3(head)
		if good && !inside {
			// These bits also turn up by chance. The next frame has to follow where this one ends.
			if next, _ := r.Peek(f.length + 4); len(next) < f.length+4 {
				good = false
			} else {
				_, good = parseMP3(next[f.length:])
			}
		}
		if !good {
			inside = false
			r.Discard(1)
			strange++
			continue
		}
		if whole, err = r.Peek(f.length); err != nil {
			break // cut off
		}
		for _, level := range f.loudness(whole[f.skip:]) {
			e.add(math.Sqrt(level)) // single granules reach far too high, this keeps them from counting for much
		}
		r.Discard(f.length)
		inside = true
		frames++
	}
	if err != nil && err != io.EOF {
		return err // too slow, or the disk
	}
	if frames < mp3Few || strange > frames*400 {
		return errors.New("not an MP3")
	}
	return nil
}

// loudness reads the step size of every granule from the side information. The spectrum is stored in these steps, so
// their size follows the level, about 1.5 dB for each count. A granule without any bits is silent.
func (f mp3Frame) loudness(side []byte) []float64 {
	b := bits{side, 0}
	granules, rest := 2, 30 // bits of a channel behind its step size
	if f.first {
		b.skip(16 + 2*f.channels) // 9 for the reservoir, 5 or 3 private ones, 4 for each channel
	} else {
		b.skip(8 + f.channels)
		granules, rest = 1, 34
	}
	out := make([]float64, granules)
	for g := range granules {
		for range f.channels {
			length := b.take(12)
			b.skip(9)
			gain := b.take(8)
			b.skip(rest)
			if length > 0 {
				out[g] += math.Exp2(float64(gain-210)/4) / float64(f.channels)
			}
		}
	}
	return out
}

// bits reads numbers that do not begin at a whole byte. Behind the end there are only zeros.
type bits struct {
	b  []byte
	at int
}

func (b *bits) skip(n int) { b.at += n }

func (b *bits) take(n int) (v int) {
	for range n {
		v <<= 1
		if i := b.at >> 3; i < len(b.b) {
			v |= int(b.b[i] >> (7 - b.at&7) & 1)
		}
		b.at++
	}
	return v
}
