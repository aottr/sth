package sthpkgs

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gopkg.in/ini.v1"
)

// https://docs.appimage.org/reference/appdir.html#ref-appdir-specification
// https://wiki.archlinux.org/title/Desktop_entries
// https://specifications.freedesktop.org/desktop-entry-spec/latest/

func actionInstallAppImage(ctx context.Context, ar *ArtifactResolved) error {
	ap, err := filepath.Abs(ar.CacheFile)
	if err != nil {
		return err
	}
	if _, err := os.Stat(ap); err != nil {
		return fmt.Errorf("AppImage not found: %w", err)
	}
	stageDir := filepath.Join(ar.InstallDir, ".extract-tmp")
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, ap, "--appimage-extract")
	cmd.Dir = stageDir
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to extract AppImage: %w", err)
		// TODO Fallback to generating desktop file...
	}
	var root string
	root = filepath.Join(stageDir, "AppDir")
	if _, err := os.Stat(root); err != nil {
		// AppDir not found, fall back to squashfs-root
		root = filepath.Join(stageDir, "squashfs-root")
		if _, err := os.Stat(root); err != nil {
			return fmt.Errorf("squashfs-root not found: %w", err)
		}
	}
	// find .desktop file
	desktopFilePath, err := findDesktopFile(root)
	if err != nil {
		return err
	}

	// find icon
	iconFilePath, err := findIcon(root)
	if err != nil {
		// ignore icon if we dont find one
		iconFilePath = ""
	}
	designatedIconFilePath := filepath.Join(ar.InstallDir, filepath.Base(iconFilePath))
	// adjust dekstop file content
	err = updateDesktopFile(desktopFilePath, ar.BinaryPath, designatedIconFilePath)
	if err != nil {
		return err
	}
	// move desktop file
	designatedDesktopFilePath := filepath.Join(ar.InstallDir, ar.BinName+".desktop")
	if err = actionMove(desktopFilePath, designatedDesktopFilePath); err != nil {
		return err
	}
	// move icon
	if iconFilePath != "" {
		if err = actionMove(iconFilePath, designatedIconFilePath); err != nil {
			return err
		}
	}
	// create symlink
	home, _ := os.UserHomeDir()
	applicationsDir := filepath.Join(home, ".local", "share", "applications")
	if err := os.MkdirAll(applicationsDir, 0o755); err != nil {
		return fmt.Errorf("ensure applications dir: %w", err)
	}
	linkPath := filepath.Join(applicationsDir, filepath.Base(designatedDesktopFilePath))
	_ = os.Remove(linkPath)
	if err := os.Symlink(designatedDesktopFilePath, linkPath); err != nil {
		return fmt.Errorf("create desktop symlink: %w", err)
	}
	return nil
}

func updateDesktopFile(desktopFilePath, execPath, iconPath string) error {
	cfg, err := ini.Load(desktopFilePath)
	if err != nil {
		return err
	}
	// Loop through all sections, some like Ghostty have multiple sections
	for _, section := range cfg.Sections() {
		if strings.ToLower(section.Name()) == "default" {
			continue
		}
		execKey := section.Key("Exec")
		if execKey != nil && execKey != (&ini.Key{}) && execKey.String() != "" {
			fmt.Printf("found Exec: %s in section %s\n", execKey.String(), section.Name())
			parts := strings.Fields(execKey.String())
			if len(parts) > 0 {
				parts[0] = execPath
				execKey.SetValue(strings.Join(parts, " "))
			}
		}

		iconKey := section.Key("Icon")
		if iconKey != nil && iconKey != (&ini.Key{}) && iconKey.String() != "" {
			fmt.Printf("found ICON: %s in section %s\n", iconKey.String(), section.Name())
			iconKey.SetValue(iconPath)
		}
	}

	return cfg.SaveTo(desktopFilePath)
}

func findDesktopFile(root string) (string, error) {
	var found string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(strings.ToLower(name), ".desktop") {
			found = p
			// Stop walking once we find the first one
			return filepath.SkipDir
		}
		return nil
	})
	if found == "" {
		return "", fmt.Errorf("no .desktop file found in extracted AppImage")
	}
	return filepath.EvalSymlinks(found)
}

func findIcon(root string) (string, error) {
	// lets check the standard first
	iconPath := filepath.Join(root, ".DirIcon")
	if _, err := os.Stat(iconPath); err == nil {
		return filepath.EvalSymlinks(iconPath)
	}

	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(strings.ToLower(name), ".png") {
			iconPath = p
			return filepath.SkipDir
		}
		return nil
	})
	if iconPath == "" {
		return "", fmt.Errorf("no icon found in extracted AppImage")
	}
	return filepath.EvalSymlinks(iconPath)
}
