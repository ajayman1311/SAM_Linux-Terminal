package nativepty

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"unsafe"
)

const (
	TIOCGPTN   = 0x80045430
	TIOCSPTLCK = 0x40045431
	TIOCSWINSZ = 0x5414
)

type Winsize struct {
	Rows uint16
	Cols uint16
	X    uint16
	Y    uint16
}

func OpenPTY() (master *os.File, slave *os.File, err error) {
	master, err = os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}

	var unlock int32 = 0
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), TIOCSPTLCK, uintptr(unsafe.Pointer(&unlock))); errno != 0 {
		master.Close()
		return nil, nil, errno
	}

	var ptn uint32
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), TIOCGPTN, uintptr(unsafe.Pointer(&ptn))); errno != 0 {
		master.Close()
		return nil, nil, errno
	}

	slaveName := fmt.Sprintf("/dev/pts/%d", ptn)
	slave, err = os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return nil, nil, err
	}

	return master, slave, nil
}

func StartShell(shellPath string, rows, cols uint16) (*os.File, *exec.Cmd, error) {
	master, slave, err := OpenPTY()
	if err != nil {
		return nil, nil, err
	}
	defer slave.Close()

	SetSize(master, rows, cols)

	cmd := exec.Command(shellPath)
	cmd.Stdin = slave
	cmd.Stdout = slave
	cmd.Stderr = slave
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid:  true,
		Setctty: true,
		Ctty:    0,
	}

	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, nil, err
	}

	return master, cmd, nil
}

func SetSize(master *os.File, rows, cols uint16) {
	if master == nil || rows == 0 || cols == 0 {
		return
	}
	ws := Winsize{Rows: rows, Cols: cols}
	_, _, _ = syscall.Syscall(syscall.SYS_IOCTL, master.Fd(), TIOCSWINSZ, uintptr(unsafe.Pointer(&ws)))
}
