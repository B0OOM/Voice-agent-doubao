package nativertc

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"voice-agent-backend/internal/config"
)

type helperTarget struct {
	runtime string
}

func resolveHelperTarget(configured string) (helperTarget, error) {
	switch normalizeRTCRuntime(configured) {
	case "auto":
		if runtime.GOOS == "linux" {
			return helperTarget{runtime: "linux"}, nil
		}
		if runtime.GOOS == "windows" {
			return helperTarget{runtime: "windows"}, nil
		}
	case "linux":
		return helperTarget{runtime: "linux"}, nil
	case "windows":
		return helperTarget{runtime: "windows"}, nil
	}

	return helperTarget{}, fmt.Errorf("unsupported rtc runtime %q", configured)
}

func normalizeRTCRuntime(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" {
		return "auto"
	}
	return value
}

func newHelperCommand(target helperTarget, executable string, sdkLibDir string, cfg *config.AppConfig, token string) (*exec.Cmd, string, error) {
	args := []string{
		"--app-id", cfg.RTCAppID,
		"--room-id", cfg.RoomID,
		"--user-id", cfg.UserID,
		"--token", token,
		"--source-language", cfg.SourceLanguage,
	}

	switch target.runtime {
	case "linux":
		command := exec.Command(executable, args...)
		command.Dir = filepath.Dir(executable)
		command.Env = withSDKLibDir(os.Environ(), sdkLibDir)
		return command, executable, nil
	case "windows":
		if runtime.GOOS == "windows" {
			command := exec.Command(executable, args...)
			command.Dir = filepath.Dir(executable)
			command.Env = withSDKBinDir(os.Environ(), sdkLibDir)
			return command, executable, nil
		}
		commandString, display, err := buildWindowsLaunchCommand(executable, sdkLibDir, args)
		if err != nil {
			return nil, "", err
		}
		command := exec.Command("cmd.exe", "/c", commandString)
		return command, display, nil
	default:
		return nil, "", fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}

func buildHelper(target helperTarget, buildScript string) error {
	switch target.runtime {
	case "linux":
		command := exec.Command("bash", buildScript)
		command.Dir = filepath.Dir(buildScript)
		output, err := command.CombinedOutput()
		if err != nil {
			return fmt.Errorf("build native rtc helper failed: %w\n%s", err, strings.TrimSpace(string(output)))
		}
		return nil
	case "windows":
		if runtime.GOOS == "windows" {
			command := exec.Command("cmd.exe", "/d", "/c", filepath.Base(buildScript))
			command.Dir = filepath.Dir(buildScript)
			output, runErr := command.CombinedOutput()
			if runErr != nil {
				return fmt.Errorf("build native rtc helper failed: %w\n%s", runErr, strings.TrimSpace(string(output)))
			}
			return nil
		}
		commandString, _, err := buildWindowsShellCommand(buildScript, "", nil)
		if err != nil {
			return err
		}
		command := exec.Command("cmd.exe", "/c", commandString)
		output, runErr := command.CombinedOutput()
		if runErr != nil {
			return fmt.Errorf("build native rtc helper failed: %w\n%s", runErr, strings.TrimSpace(string(output)))
		}
		return nil
	default:
		return fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}

func buildWindowsLaunchCommand(executable string, sdkLibDir string, args []string) (string, string, error) {
	commandString, display, err := buildWindowsShellCommand(executable, sdkLibDir, args)
	if err != nil {
		return "", "", err
	}
	return commandString, display, nil
}

func buildWindowsShellCommand(targetPath string, sdkLibDir string, args []string) (string, string, error) {
	targetWindowsPath, err := toWindowsPath(targetPath)
	if err != nil {
		return "", "", err
	}

	quotedArgs := make([]string, 0, len(args))
	for _, arg := range args {
		quotedArgs = append(quotedArgs, quoteWindowsArg(arg))
	}

	command := fmt.Sprintf("\"%s\"", targetWindowsPath)
	if len(quotedArgs) > 0 {
		command += " " + strings.Join(quotedArgs, " ")
	}

	if strings.TrimSpace(sdkLibDir) == "" {
		return command, targetWindowsPath, nil
	}

	sdkWindowsPath, err := toWindowsPath(sdkLibDir)
	if err != nil {
		return "", "", err
	}

	return fmt.Sprintf("set \"PATH=%s;%%PATH%%\" && %s", sdkWindowsPath, command), targetWindowsPath, nil
}

func toWindowsPath(path string) (string, error) {
	if runtime.GOOS == "windows" {
		return filepath.Clean(path), nil
	}

	output, err := exec.Command("wslpath", "-w", path).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("convert path to windows format failed: %w (%s)", err, strings.TrimSpace(string(output)))
	}
	return strings.TrimSpace(string(output)), nil
}

func quoteWindowsArg(value string) string {
	return fmt.Sprintf("\"%s\"", strings.ReplaceAll(value, "\"", "\\\""))
}

func withSDKLibDir(env []string, sdkLibDir string) []string {
	pathValue := ""
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		upper := strings.ToUpper(entry)
		if strings.HasPrefix(upper, "LD_LIBRARY_PATH=") {
			separator := strings.Index(entry, "=")
			if separator >= 0 && separator < len(entry)-1 {
				pathValue = entry[separator+1:]
			}
			continue
		}
		filtered = append(filtered, entry)
	}

	if pathValue == "" {
		pathValue = os.Getenv("LD_LIBRARY_PATH")
	}

	if strings.TrimSpace(pathValue) == "" {
		filtered = append(filtered, "LD_LIBRARY_PATH="+sdkLibDir)
		return filtered
	}

	filtered = append(filtered, "LD_LIBRARY_PATH="+sdkLibDir+string(os.PathListSeparator)+pathValue)
	return filtered
}

func withSDKBinDir(env []string, sdkBinDir string) []string {
	pathValue := ""
	filtered := make([]string, 0, len(env)+1)
	for _, entry := range env {
		upper := strings.ToUpper(entry)
		if strings.HasPrefix(upper, "PATH=") {
			separator := strings.Index(entry, "=")
			if separator >= 0 && separator < len(entry)-1 {
				pathValue = entry[separator+1:]
			}
			continue
		}
		filtered = append(filtered, entry)
	}

	if pathValue == "" {
		pathValue = os.Getenv("PATH")
	}

	if strings.TrimSpace(pathValue) == "" {
		filtered = append(filtered, "PATH="+sdkBinDir)
		return filtered
	}

	filtered = append(filtered, "PATH="+sdkBinDir+string(os.PathListSeparator)+pathValue)
	return filtered
}
