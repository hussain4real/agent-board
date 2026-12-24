package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
	"unsafe"

	"app/internal/setup"
	"golang.org/x/sys/windows"
)

func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW, HideWindow: true}
}
func controlEndpoint(root string) string { return `\\.\pipe\AgentBoard-` + setup.Challenge(root) }
func connectControl(root string) (io.ReadWriteCloser, error) {
	name, err := windows.UTF16PtrFromString(controlEndpoint(root))
	if err != nil {
		return nil, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	pipe, err := windows.CreateFile(name, windows.GENERIC_READ|windows.FILE_WRITE_DATA, 0, nil, windows.OPEN_EXISTING,
		windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		return nil, err
	}
	sd, err := windows.GetSecurityInfo(pipe, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err == nil {
		owner, _, ownerErr := sd.Owner()
		if ownerErr == nil && owner != nil && owner.Equals(user.User.Sid) {
			return os.NewFile(uintptr(pipe), "agent-board"), nil
		}
	}
	windows.CloseHandle(pipe)
	return nil, errors.New("cannot verify the local helper owner")
}
func serveControl(ctx context.Context, root string, handle func(io.ReadWriteCloser)) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	descriptor, err := windows.SecurityDescriptorFromString("O:" + user.User.Sid.String() + "D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	security := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: descriptor}
	name, err := windows.UTF16PtrFromString(controlEndpoint(root))
	if err != nil {
		return err
	}
	flags := uint32(windows.PIPE_ACCESS_DUPLEX | windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	for ctx.Err() == nil {
		pipe, err := windows.CreateNamedPipe(name, flags, windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS,
			windows.PIPE_UNLIMITED_INSTANCES, 65536, 65536, 1000, security)
		if err != nil {
			return err
		}
		flags = windows.PIPE_ACCESS_DUPLEX
		// Install the wakeup only when an instance exists, including when
		// cancellation races with creation of the next instance.
		stop := context.AfterFunc(ctx, func() {
			if client, err := connectControl(root); err == nil {
				client.Close()
			}
		})
		err = windows.ConnectNamedPipe(pipe, nil)
		stop()
		if ctx.Err() != nil {
			windows.CloseHandle(pipe)
			return nil
		}
		if err != nil && err != windows.ERROR_PIPE_CONNECTED {
			windows.CloseHandle(pipe)
			if err == windows.ERROR_NO_DATA {
				continue
			}
			return err
		}
		go handle(&controlPipe{os.NewFile(uintptr(pipe), "agent-board")})
	}
	return nil
}

type controlPipe struct{ *os.File }

func (p *controlPipe) Close() error {
	// Do not discard the response while the other end is still reading it.
	handle := windows.Handle(p.Fd())
	windows.FlushFileBuffers(handle)
	windows.DisconnectNamedPipe(handle)
	return p.File.Close()
}
