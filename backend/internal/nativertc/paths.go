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

func helperSourcePath() (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "backend", "native", "rtc_helper", "rtc_helper.cpp"), nil
}

func helperBuildScriptPath() (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "backend", "native", "rtc_helper", "build.bat"), nil
}

func helperBinaryPath() (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "backend", "native", "rtc_helper", "rtc_helper.exe"), nil
}

func sdkRootPath() (string, error) {
	root, err := repoRoot()
	if err != nil {
		return "", err
	}

	candidates, err := filepath.Glob(filepath.Join(root, "VolcEngineRTC_Windows_*"))
	if err != nil {
		return "", err
	}
	for _, candidate := range candidates {
		sdkRoot := filepath.Join(candidate, "VolcEngineRTC")
		if _, err := os.Stat(filepath.Join(sdkRoot, "include", "bytertc_engine.h")); err == nil {
			return sdkRoot, nil
		}
	}

	return "", fmt.Errorf("VolcEngineRTC Windows SDK not found under %s", root)
}

func sdkBinPath() (string, error) {
	root, err := sdkRootPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "bin", "x64"), nil
}
