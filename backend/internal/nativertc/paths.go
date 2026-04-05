package nativertc

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func repoRoot() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return "", fmt.Errorf("resolve nativertc package path failed")
	}

	root := filepath.Dir(file)
	for range 3 {
		root = filepath.Dir(root)
	}
	return root, nil
}

func helperSourcePath(target helperTarget) (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "backend", "native", "rtc_helper", "rtc_helper.cpp"), nil
}

func helperBuildScriptPath(target helperTarget) (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	switch target.runtime {
	case "linux":
		return filepath.Join(root, "backend", "native", "rtc_helper", "build.sh"), nil
	case "windows":
		return filepath.Join(root, "backend", "native", "rtc_helper", "build.bat"), nil
	default:
		return "", fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}

func helperBinaryPath(target helperTarget) (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	switch target.runtime {
	case "linux":
		return filepath.Join(root, "backend", "native", "rtc_helper", "rtc_helper"), nil
	case "windows":
		return filepath.Join(root, "backend", "native", "rtc_helper", "rtc_helper.exe"), nil
	default:
		return "", fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}

func sdkRootPath(target helperTarget) (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}

	switch target.runtime {
	case "windows":
		candidates, globErr := filepath.Glob(filepath.Join(root, "VolcEngineRTC_Windows_*"))
		if globErr != nil {
			return "", globErr
		}
		for _, candidate := range candidates {
			sdkRoot := filepath.Join(candidate, "VolcEngineRTC")
			if _, statErr := os.Stat(filepath.Join(sdkRoot, "include", "bytertc_engine.h")); statErr == nil {
				return sdkRoot, nil
			}
		}
		return "", fmt.Errorf("VolcEngineRTC Windows SDK not found under %s", root)
	case "linux":
		candidatePatterns := []string{
			filepath.Join(root, "VolcengineRTC_QuickStart_Linux_Terminal_*", "QuickStart_Terminal_Demo", "third_party", "Linux", "VolcEngineRTC_x86"),
			filepath.Join(root, "VolcengineRTC_QuickStart_Linux_Terminal_*", "QuickStart_Terminal_Demo", "third_party", "Linux", "VolcEngineRTC_arm"),
			filepath.Join(root, "VolcEngineRTC_Linux_*"),
		}
		for _, pattern := range candidatePatterns {
			candidates, globErr := filepath.Glob(pattern)
			if globErr != nil {
				return "", globErr
			}
			for _, candidate := range candidates {
				if _, statErr := os.Stat(filepath.Join(candidate, "include", "bytertc_engine.h")); statErr == nil {
					return candidate, nil
				}
			}
		}
		return "", fmt.Errorf("VolcEngineRTC Linux SDK not found under %s", root)
	default:
		return "", fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}

func sdkBinPath(target helperTarget) (string, error) {
	root, err := sdkRootPath(target)
	if err != nil {
		return "", err
	}
	switch target.runtime {
	case "linux":
		return filepath.Join(root, "lib"), nil
	case "windows":
		return filepath.Join(root, "bin", "x64"), nil
	default:
		return "", fmt.Errorf("unsupported helper target %q", target.runtime)
	}
}
