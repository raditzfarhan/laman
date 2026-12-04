package install

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("vs_BuildTools.exe: %w", err)
	}
	if !HaveBuildTools() {
		return fmt.Errorf("the Build Tools installer finished but the C++ tools were not found")
	}
	return nil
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
