package install

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// runStreaming runs exe with no console window of its own, its output
// going to stdout and stderr.
func runStreaming(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd.Run()
}

// hiddenCmd is exec.Command that opens no console window: the daemon has no
// console, so a console program would otherwise flash one.
func hiddenCmd(exe string, args ...string) *exec.Cmd {
	cmd := exec.Command(exe, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

func vswhereExe() string {
	pf := os.Getenv("ProgramFiles(x86)")
	if pf == "" {
		return ""
	}
	return filepath.Join(pf, "Microsoft Visual Studio", "Installer", "vswhere.exe")
}

// HaveBuildTools reports whether Visual Studio's C++ x64 tools (the linker
// Rust uses on Windows) are installed. vswhere ships with the Visual Studio
// Installer; without it there are no Build Tools.
func HaveBuildTools() bool {
	vw := vswhereExe()
	if vw == "" || !exists(vw) {
		return false
	}
	cmd := exec.Command(vw, "-products", "*", "-requires", "Microsoft.VisualStudio.Component.VC.Tools.x86.x64", "-property", "installationPath")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	out, err := cmd.Output()
	return err == nil && len(vswherePaths(string(out))) > 0
}

// InstallBuildTools downloads Microsoft's Build Tools bootstrapper and runs
// it for the C++ workload. Windows shows its UAC prompt. aka.ms publishes no
// checksum, so the file must carry a valid Authenticode signature.
func InstallBuildTools() error {
	fmt.Println("Installing the C++ Build Tools (Windows will ask for admin rights)")
	exe, err := fetchAs(buildToolsURL, "vs_BuildTools.exe", "")
	if err != nil {
		return err
	}
	if err := verifySigned(exe); err != nil {
		return fmt.Errorf("vs_BuildTools.exe: %w", err)
	}
	cmd := exec.Command(exe, buildToolsArgs()...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); restartRequired(err) {
		fmt.Println("Restart Windows to finish the Build Tools install.")
	} else if err != nil {
		if !needsElevation(err) {
			return fmt.Errorf("vs_BuildTools.exe: %w", err)
		}
		// CreateProcess cannot start an installer whose manifest asks for
		// administrator; ShellExecuteEx can, with the UAC prompt.
		if err := runElevated(exe, buildToolsArgs()); err != nil {
			return fmt.Errorf("vs_BuildTools.exe: %w", err)
		}
	}
	if !HaveBuildTools() {
		return fmt.Errorf("the Build Tools installer finished but the C++ tools were not found")
	}
	return nil
}

// restartRequired reports whether err is the installer's exit code 3010:
// installed, Windows must restart (laman already runs as administrator).
func restartRequired(err error) bool {
	var ee *exec.ExitError
	return errors.As(err, &ee) && ee.ExitCode() == 3010
}

// needsElevation reports whether err is Windows saying the program must run
// as administrator (ERROR_ELEVATION_REQUIRED).
func needsElevation(err error) bool {
	return errors.Is(err, windows.ERROR_ELEVATION_REQUIRED)
}

// shellExecuteInfo is SHELLEXECUTEINFOW; x/sys/windows has no ShellExecuteEx.
type shellExecuteInfo struct {
	Size          uint32
	Mask          uint32
	Hwnd          windows.Handle
	Verb          *uint16
	File          *uint16
	Parameters    *uint16
	Directory     *uint16
	Show          int32
	InstApp       windows.Handle
	IDList        uintptr
	Class         *uint16
	KeyClass      windows.Handle
	HotKey        uint32
	IconOrMonitor windows.Handle
	Process       windows.Handle
}

const seeMaskNoCloseProcess = 0x00000040

var procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// runElevated runs exe with args through the "runas" verb (UAC prompt), waits
// for it and checks its exit code. 3010 means success, restart required.
func runElevated(exe string, args []string) error {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = windows.EscapeArg(a)
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	if err != nil {
		return err
	}
	info := shellExecuteInfo{Mask: seeMaskNoCloseProcess, Verb: verb, File: file, Parameters: params, Show: windows.SW_NORMAL}
	info.Size = uint32(unsafe.Sizeof(info))
	if r, _, e := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return fmt.Errorf("could not start it elevated: %w", e)
	}
	if info.Process == 0 {
		return errors.New("Windows returned no process to wait for")
	}
	defer windows.CloseHandle(info.Process)
	if _, err := windows.WaitForSingleObject(info.Process, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.Process, &code); err != nil {
		return err
	}
	switch code {
	case 0:
		return nil
	case 3010:
		fmt.Println("Restart Windows to finish the Build Tools install.")
		return nil
	}
	return fmt.Errorf("the installer exited with code %d", code)
}

// verifySigned requires a valid Authenticode signature on path.
func verifySigned(path string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	data := &windows.WinTrustData{
		Size:             uint32(unsafe.Sizeof(windows.WinTrustData{})),
		UIChoice:         windows.WTD_UI_NONE,
		RevocationChecks: windows.WTD_REVOKE_WHOLECHAIN,
		UnionChoice:      windows.WTD_CHOICE_FILE,
		StateAction:      windows.WTD_STATEACTION_VERIFY,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&windows.WinTrustFileInfo{
			Size:     uint32(unsafe.Sizeof(windows.WinTrustFileInfo{})),
			FilePath: p,
		}),
	}
	verr := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	data.StateAction = windows.WTD_STATEACTION_CLOSE
	windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	if verr != nil {
		return fmt.Errorf("no valid Authenticode signature: %w", verr)
	}
	return nil
}
