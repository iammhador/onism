package sshx

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

// A computer's sound, beside its screen. VNC has none, so ONISM records
// what the computer plays (PulseAudio or PipeWire, with parec) and sends it
// through the same SSH connection: as Opus when ffmpeg is there and the
// viewer can play it (about 14 KB a second), otherwise as plain samples
// (about 190 KB a second). 48 kHz, stereo.

// soundScript prints "ONISM-SND opus" or "ONISM-SND pcm", then the sound.
// Like wayvncScript it ends with its input, or when that goes quiet for a
// minute. $F: opus or pcm, what the viewer can play.
const soundScript = `umask 077; R=${XDG_RUNTIME_DIR:-/run/user/$(id -u)}; export XDG_RUNTIME_DIR="$R"
command -v parec >/dev/null 2>&1 || { echo "ONISM-NEED $(uname -s) $(for p in pacman apt-get dnf zypper; do command -v $p >/dev/null 2>&1 && echo $p && break; done)"; exit 1; }
[ "$F" = opus ] && ffmpeg -hide_banner -h encoder=libopus 2>/dev/null | grep -q '^Encoder libopus' || F=pcm
T=$(mktemp -d "${TMPDIR:-/tmp}/onism-snd.XXXXXX") && mkfifo "$T/s" || { echo "ONISM-ERR no private folder"; exit 1; }
P=; Q=; L=
done_() { trap - EXIT HUP INT TERM PIPE; kill $P $Q $L 2>/dev/null; rm -f "$T/s"; rmdir "$T" 2>/dev/null; exit 0; }
trap done_ EXIT HUP INT TERM PIPE
echo "ONISM-SND $F"
rec() { exec parec -d @DEFAULT_MONITOR@ --format=s16le --rate=48000 --channels=2 --latency-msec=20 --client-name=ONISM --stream-name=Screen; }
exec 3<&0
if [ "$F" = opus ]; then
  rec > "$T/s" < /dev/null 3<&- & P=$!
  ffmpeg -hide_banner -loglevel error -fflags nobuffer -probesize 32 -analyzeduration 0 -f s16le -ar 48000 -ac 2 -i - -c:a libopus -b:a 96k -frame_duration 20 -f ogg -page_duration 20000 -flush_packets 1 - < "$T/s" 3<&- & Q=$!
else
  rec < /dev/null 3<&- & P=$!; Q=$P
fi
( while [ -n "$(timeout 60 head -c 1 <&3)" ]; do :; done; kill $P $Q ) > /dev/null 2>&1 & L=$!
wait $Q`

// Sound is the sound of one open screen.
type Sound struct {
	Opus bool
	N    int // which of the screen's sounds: a ticket is for one of them

	s     *ssh.Session
	stdin io.WriteCloser
	ch    chan []byte // Opus packets, or 20 ms of samples
	stop  chan struct{}
	once  sync.Once
	ended chan struct{} // the session is over

	mu   sync.Mutex
	used bool
}

// SoundNeeds: the computer has no parec. Command installs it ("" if unknown).
type SoundNeeds struct{ Message, Command string }

func (e *SoundNeeds) Error() string { return e.Message }

func soundNeeds(line string) *SoundNeeds {
	f := strings.Fields(line)
	if len(f) > 0 && f[0] != "Linux" {
		return &SoundNeeds{Message: "Sound can be played from Linux computers only."}
	}
	n := &SoundNeeds{Message: "Playing this computer's sound needs a small program there, parec."}
	if len(f) > 1 {
		n.Command = map[string]string{"pacman": "sudo pacman -S --needed libpulse", "apt-get": "sudo apt-get install pulseaudio-utils", "dnf": "sudo dnf install pulseaudio-utils", "zypper": "sudo zypper install pulseaudio-utils"}[f[1]]
	}
	return n
}

// stderrTail collects a program's last words.
type stderrTail struct{ r *ring }

func (w stderrTail) Write(p []byte) (int, error) { w.r.Write(p); return len(p), nil }

// StartSound records the computer's sound for this screen's viewer; an
// earlier one ends. It waits until sound really arrives.
func (v *VNC) StartSound(ctx context.Context, opus bool) (*Sound, error) {
	v.mu.Lock()
	v.sounds++
	n := v.sounds
	v.mu.Unlock()
	s, err := within(ctx, 12*time.Second, v.c.NewSession, func(s *ssh.Session) { s.Close() })
	if err != nil {
		return nil, err
	}
	snd := &Sound{N: n, s: s, ch: make(chan []byte, 50), stop: make(chan struct{}), ended: make(chan struct{})}
	fail := func(err error) (*Sound, error) { snd.Close(); return nil, err }
	last := newRing(400)
	s.Stderr = stderrTail{last}
	if snd.stdin, err = s.StdinPipe(); err != nil {
		return fail(err)
	}
	out, err := s.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	f := "pcm"
	if opus {
		f = "opus"
	}
	if err := s.Start("exec env F=" + f + " sh -c " + ShellQuote(soundScript)); err != nil {
		return fail(err)
	}
	br := bufio.NewReaderSize(out, 32<<10)
	first := make(chan error, 1)
	go snd.read(br, first)
	go beatTo(snd.stdin, snd.stop)
	select {
	case err = <-first:
	case <-time.After(10 * time.Second):
		err = errors.New("no sound came from that computer")
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		snd.Close()
		var need *SoundNeeds
		if errors.As(err, &need) || ctx.Err() != nil {
			return nil, err
		}
		<-snd.ended // its last words may come after the end of the sound
		if why := firstLineOf(string(last.Bytes())); why != "" {
			err = errors.New("the sound didn't start there: " + why)
		}
		return nil, err
	}
	v.mu.Lock()
	if v.gone || v.sounds != n {
		gone := v.gone
		v.mu.Unlock()
		if gone {
			return fail(errors.New("that screen is closed"))
		}
		return fail(errors.New("a newer request plays the sound"))
	}
	old := v.sound
	v.sound = snd
	v.mu.Unlock()
	if old != nil {
		old.Close()
	}
	time.AfterFunc(30*time.Second, func() { // nobody came for it
		snd.mu.Lock()
		used := snd.used
		snd.mu.Unlock()
		if !used {
			snd.Close()
		}
	})
	return snd, nil
}

func firstLineOf(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

// read takes the sound in as it comes. first gets nil with the first piece
// of it, or why there is none.
func (snd *Sound) read(br *bufio.Reader, first chan<- error) {
	defer close(snd.ch)
	told := false
	tell := func(err error) {
		if !told {
			told = true
			first <- err
		}
	}
	defer tell(errors.New("the sound ended at once"))
	for {
		b, err := br.ReadSlice('\n') // no longer than br's buffer
		l := strings.TrimSpace(string(b))
		if k, ok := strings.CutPrefix(l, "ONISM-SND "); ok {
			snd.Opus = k == "opus"
			break
		}
		if n, ok := strings.CutPrefix(l, "ONISM-NEED "); ok {
			tell(soundNeeds(n))
			return
		}
		if why, ok := strings.CutPrefix(l, "ONISM-ERR "); ok {
			tell(errors.New("the sound didn't start there: " + why))
			return
		}
		if err != nil {
			return
		}
	}
	put := func(b []byte) {
		tell(nil)
		for {
			select {
			case snd.ch <- b:
				return
			default:
			}
			// The link is slower than the sound: late sound is worse than a
			// gap, so the oldest goes.
			select {
			case <-snd.ch:
			default:
			}
		}
	}
	if snd.Opus {
		_ = oggPackets(br, put)
		return
	}
	for {
		b := make([]byte, 3840) // 20 ms
		if _, err := io.ReadFull(br, b); err != nil {
			return
		}
		put(b)
	}
}

// oggPackets hands over each Opus packet of an Ogg stream (RFC 3533, 7845),
// without the two header packets.
func oggPackets(r io.Reader, put func([]byte)) error {
	var h [27]byte
	var pkt []byte
	n := 0
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return err
		}
		if string(h[:4]) != "OggS" {
			return errors.New("not an Ogg stream")
		}
		lace := make([]byte, h[26])
		if _, err := io.ReadFull(r, lace); err != nil {
			return err
		}
		for _, l := range lace {
			i := len(pkt)
			pkt = append(pkt, make([]byte, l)...)
			if _, err := io.ReadFull(r, pkt[i:]); err != nil {
				return err
			}
			if len(pkt) > 64<<10 {
				return errors.New("an Opus packet is too long")
			}
			if l == 255 {
				continue // goes on in the next segment
			}
			if n++; n > 2 && len(pkt) > 0 {
				put(pkt)
			}
			pkt = nil
		}
	}
}

// TakeSound: the screen's sound number n, for its one listener.
func (v *VNC) TakeSound(n int) *Sound {
	v.mu.Lock()
	snd := v.sound
	v.mu.Unlock()
	if snd == nil || snd.N != n {
		return nil
	}
	snd.mu.Lock()
	defer snd.mu.Unlock()
	if snd.used {
		return nil
	}
	snd.used = true
	return snd
}

// Play sends the sound, piece by piece, until it or the listener ends.
func (snd *Sound) Play(ctx context.Context, send func([]byte) error) {
	defer snd.Close()
	for {
		select {
		case b, ok := <-snd.ch:
			if !ok || send(b) != nil {
				return
			}
		case <-snd.stop:
			return
		case <-ctx.Done():
			return
		}
	}
}

// Close stops the recording there.
func (snd *Sound) Close() {
	snd.once.Do(func() {
		close(snd.stop)
		if snd.stdin != nil {
			snd.stdin.Close() // the script ends with its input
		}
		go func() {
			defer close(snd.ended)
			gone := make(chan struct{})
			go func() { _ = snd.s.Wait(); close(gone) }()
			select {
			case <-gone:
			case <-time.After(4 * time.Second):
			}
			snd.s.Close()
		}()
	})
}
