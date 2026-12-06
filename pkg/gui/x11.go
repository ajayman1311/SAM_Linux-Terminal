package gui

import (
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
)

type X11Window struct {
	conn          net.Conn
	winID         uint32
	gcID          uint32
	rootID        uint32
	visualID      uint32
	depth         byte
	Width         uint16
	Height        uint16
	Frame         *image.RGBA
	frameMu       sync.Mutex
	clipMu        sync.Mutex
	clipboardText string
	atomClipboard uint32
	atomUTF8      uint32
	atomProp      uint32
}

func ConnectX11(width, height uint16) (*X11Window, error) {
	disp := os.Getenv("DISPLAY")
	sockPath := "/tmp/.X11-unix/X0"
	if len(disp) > 1 && disp[0] == ':' {
		num := disp[1:]
		for i, c := range num {
			if c == '.' {
				num = num[:i]
				break
			}
		}
		sockPath = "/tmp/.X11-unix/X" + num
	}

	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return nil, fmt.Errorf("X11 socket dial failed (%s): %w", sockPath, err)
	}

	authName, authData := readXAuthority()

	setup := make([]byte, 12+pad(len(authName))+pad(len(authData)))
	setup[0] = 'l'
	binary.LittleEndian.PutUint16(setup[2:4], 11)
	binary.LittleEndian.PutUint16(setup[6:8], uint16(len(authName)))
	binary.LittleEndian.PutUint16(setup[8:10], uint16(len(authData)))
	copy(setup[12:], authName)
	copy(setup[12+pad(len(authName)):], authData)

	if _, err := conn.Write(setup); err != nil {
		return nil, err
	}

	hdr := make([]byte, 8)
	if _, err := io.ReadFull(conn, hdr); err != nil {
		return nil, err
	}
	if hdr[0] != 1 {
		return nil, fmt.Errorf("X11 auth rejected (status %d)", hdr[0])
	}

	addLen := int(binary.LittleEndian.Uint16(hdr[6:8])) * 4
	body := make([]byte, addLen)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}

	resBase := binary.LittleEndian.Uint32(body[4:8])
	vendorLen := pad(int(binary.LittleEndian.Uint16(body[16:18])))
	numFormats := int(body[21])
	screenOffset := 32 + vendorLen + (numFormats * 8)

	rootID := binary.LittleEndian.Uint32(body[screenOffset : screenOffset+4])
	visualID := binary.LittleEndian.Uint32(body[screenOffset+32 : screenOffset+36])
	depth := body[screenOffset+38]

	w := &X11Window{
		conn:     conn,
		winID:    resBase + 1,
		gcID:     resBase + 2,
		rootID:   rootID,
		visualID: visualID,
		depth:    depth,
		Width:    width,
		Height:   height,
		Frame:    image.NewRGBA(image.Rect(0, 0, int(width), int(height))),
	}

	w.createAndMapWindow()
	w.atomClipboard = w.internAtom("CLIPBOARD")
	w.atomUTF8 = w.internAtom("UTF8_STRING")
	w.atomProp = w.internAtom("SAM_PASTE_PROP")
	return w, nil
}

func (w *X11Window) ResizeFrame(newW, newH uint16) {
	if newW < 100 || newH < 80 {
		return
	}
	w.frameMu.Lock()
	defer w.frameMu.Unlock()
	if w.Width == newW && w.Height == newH {
		return
	}
	w.Width = newW
	w.Height = newH
	w.Frame = image.NewRGBA(image.Rect(0, 0, int(newW), int(newH)))
}

func (w *X11Window) createAndMapWindow() {
	cw := make([]byte, 40)
	cw[0] = 1
	cw[1] = w.depth
	binary.LittleEndian.PutUint16(cw[2:4], 10)
	binary.LittleEndian.PutUint32(cw[4:8], w.winID)
	binary.LittleEndian.PutUint32(cw[8:12], w.rootID)
	binary.LittleEndian.PutUint16(cw[16:18], w.Width)
	binary.LittleEndian.PutUint16(cw[18:20], w.Height)
	binary.LittleEndian.PutUint16(cw[22:24], 1)
	binary.LittleEndian.PutUint32(cw[24:28], w.visualID)
	binary.LittleEndian.PutUint32(cw[28:32], 0x00000002|0x00000800)
	binary.LittleEndian.PutUint32(cw[32:36], 0x000F111A)
	mask := uint32(0x00000001 | 0x00000004 | 0x00000008 | 0x00002000 | 0x00008000 | 0x00020000)
	binary.LittleEndian.PutUint32(cw[36:40], mask)
	_, _ = w.conn.Write(cw)

	title := "Sam Linux Terminal"
	cp := make([]byte, 24+pad(len(title)))
	cp[0] = 18
	binary.LittleEndian.PutUint16(cp[2:4], uint16(len(cp)/4))
	binary.LittleEndian.PutUint32(cp[4:8], w.winID)
	binary.LittleEndian.PutUint32(cp[8:12], 39)
	binary.LittleEndian.PutUint32(cp[12:16], 31)
	cp[16] = 8
	binary.LittleEndian.PutUint32(cp[20:24], uint32(len(title)))
	copy(cp[24:], title)
	_, _ = w.conn.Write(cp)

	gc := make([]byte, 20)
	gc[0] = 55
	binary.LittleEndian.PutUint16(gc[2:4], 5)
	binary.LittleEndian.PutUint32(gc[4:8], w.gcID)
	binary.LittleEndian.PutUint32(gc[8:12], w.winID)
	binary.LittleEndian.PutUint32(gc[12:16], 0x00010000)
	binary.LittleEndian.PutUint32(gc[16:20], 0)
	_, _ = w.conn.Write(gc)

	mw := make([]byte, 8)
	mw[0] = 8
	binary.LittleEndian.PutUint16(mw[2:4], 2)
	binary.LittleEndian.PutUint32(mw[4:8], w.winID)
	_, _ = w.conn.Write(mw)
}

func (w *X11Window) internAtom(name string) uint32 {
	req := make([]byte, 8+pad(len(name)))
	req[0] = 16
	binary.LittleEndian.PutUint16(req[2:4], uint16(len(req)/4))
	binary.LittleEndian.PutUint16(req[4:6], uint16(len(name)))
	copy(req[8:], name)
	_, _ = w.conn.Write(req)

	rep := make([]byte, 32)
	_, _ = io.ReadFull(w.conn, rep)
	return binary.LittleEndian.Uint32(rep[8:12])
}

func (w *X11Window) SetClipboard(text string) {
	w.clipMu.Lock()
	w.clipboardText = text
	w.clipMu.Unlock()

	for _, sel := range []uint32{1, w.atomClipboard} {
		pkt := make([]byte, 16)
		pkt[0] = 22
		binary.LittleEndian.PutUint16(pkt[2:4], 4)
		binary.LittleEndian.PutUint32(pkt[4:8], w.winID)
		binary.LittleEndian.PutUint32(pkt[8:12], sel)
		_, _ = w.conn.Write(pkt)
	}
}

func (w *X11Window) RequestPaste(primary bool) {
	sel := w.atomClipboard
	if primary {
		sel = 1
	}
	pkt := make([]byte, 24)
	pkt[0] = 24
	binary.LittleEndian.PutUint16(pkt[2:4], 6)
	binary.LittleEndian.PutUint32(pkt[4:8], w.winID)
	binary.LittleEndian.PutUint32(pkt[8:12], sel)
	binary.LittleEndian.PutUint32(pkt[12:16], w.atomUTF8)
	binary.LittleEndian.PutUint32(pkt[16:20], w.atomProp)
	_, _ = w.conn.Write(pkt)
}

func (w *X11Window) PresentFrame() {
	w.frameMu.Lock()
	defer w.frameMu.Unlock()

	stride := int(w.Width) * 4
	if stride <= 0 {
		return
	}
	maxRowsPerChunk := 200000 / stride
	if maxRowsPerChunk < 1 {
		maxRowsPerChunk = 1
	}

	for y := 0; y < int(w.Height); y += maxRowsPerChunk {
		h := maxRowsPerChunk
		if y+h > int(w.Height) {
			h = int(w.Height) - y
		}
		start := y * stride
		end := (y + h) * stride
		if end > len(w.Frame.Pix) {
			break
		}
		chunk := w.Frame.Pix[start:end]

		totalDwords := uint16(6 + (len(chunk) / 4))
		pkt := make([]byte, 24+len(chunk))
		pkt[0] = 72
		pkt[1] = 2
		binary.LittleEndian.PutUint16(pkt[2:4], totalDwords)
		binary.LittleEndian.PutUint32(pkt[4:8], w.winID)
		binary.LittleEndian.PutUint32(pkt[8:12], w.gcID)
		binary.LittleEndian.PutUint16(pkt[12:14], w.Width)
		binary.LittleEndian.PutUint16(pkt[14:16], uint16(h))
		binary.LittleEndian.PutUint16(pkt[16:18], 0)
		binary.LittleEndian.PutUint16(pkt[18:20], uint16(y))
		pkt[21] = w.depth
		copy(pkt[24:], chunk)
		_, _ = w.conn.Write(pkt)
	}
}

func (w *X11Window) ReadEvent() ([]byte, error) {
	ev := make([]byte, 32)
	if _, err := io.ReadFull(w.conn, ev); err != nil {
		return nil, err
	}
	evType := ev[0] & 0x7f
	if evType == 4 || evType == 12 {
		sf := make([]byte, 12)
		sf[0] = 42
		sf[1] = 1
		binary.LittleEndian.PutUint16(sf[2:4], 3)
		binary.LittleEndian.PutUint32(sf[4:8], w.winID)
		_, _ = w.conn.Write(sf)
	}

	if evType == 30 {
		reqWin := binary.LittleEndian.Uint32(ev[8:12])
		sel := binary.LittleEndian.Uint32(ev[12:16])
		target := binary.LittleEndian.Uint32(ev[16:20])
		prop := binary.LittleEndian.Uint32(ev[20:24])
		ts := binary.LittleEndian.Uint32(ev[4:8])

		w.clipMu.Lock()
		txt := []byte(w.clipboardText)
		w.clipMu.Unlock()

		cp := make([]byte, 24+pad(len(txt)))
		cp[0] = 18
		binary.LittleEndian.PutUint16(cp[2:4], uint16(len(cp)/4))
		binary.LittleEndian.PutUint32(cp[4:8], reqWin)
		binary.LittleEndian.PutUint32(cp[8:12], prop)
		binary.LittleEndian.PutUint32(cp[12:16], target)
		cp[16] = 8
		binary.LittleEndian.PutUint32(cp[20:24], uint32(len(txt)))
		copy(cp[24:], txt)
		_, _ = w.conn.Write(cp)

		sn := make([]byte, 44)
		sn[0] = 25
		binary.LittleEndian.PutUint16(sn[2:4], 11)
		binary.LittleEndian.PutUint32(sn[4:8], reqWin)
		sn[12] = 31
		binary.LittleEndian.PutUint32(sn[16:20], ts)
		binary.LittleEndian.PutUint32(sn[20:24], reqWin)
		binary.LittleEndian.PutUint32(sn[24:28], sel)
		binary.LittleEndian.PutUint32(sn[28:32], target)
		binary.LittleEndian.PutUint32(sn[32:36], prop)
		_, _ = w.conn.Write(sn)
	}

	return ev, nil
}

func (w *X11Window) ReadProperty() string {
	gp := make([]byte, 24)
	gp[0] = 20
	gp[1] = 1
	binary.LittleEndian.PutUint16(gp[2:4], 6)
	binary.LittleEndian.PutUint32(gp[4:8], w.winID)
	binary.LittleEndian.PutUint32(gp[8:12], w.atomProp)
	binary.LittleEndian.PutUint32(gp[20:24], 8192)
	_, _ = w.conn.Write(gp)

	rep := make([]byte, 32)
	if _, err := io.ReadFull(w.conn, rep); err != nil {
		return ""
	}
	valLen := int(binary.LittleEndian.Uint32(rep[16:20]))
	if valLen == 0 {
		return ""
	}
	buf := make([]byte, pad(valLen))
	_, _ = io.ReadFull(w.conn, buf)
	return string(buf[:valLen])
}

func pad(n int) int {
	return (n + 3) &^ 3
}

func readXAuthority() (string, []byte) {
	home, _ := os.UserHomeDir()
	data, err := os.ReadFile(filepath.Join(home, ".Xauthority"))
	if err != nil || len(data) < 12 {
		return "", nil
	}
	off := 2
	addrLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2 + addrLen
	numLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2 + numLen
	nameLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2
	name := string(data[off : off+nameLen])
	off += nameLen
	cookieLen := int(binary.BigEndian.Uint16(data[off : off+2]))
	off += 2
	cookie := data[off : off+cookieLen]
	return name, cookie
}
