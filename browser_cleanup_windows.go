//go:build windows

package chromedp

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// browserCommandLine reads the process command line.
func browserCommandLine(h windows.Handle) (string, error) {
	const processCommandLineInformation = 60

	var size uint32

	_ = windows.NtQueryInformationProcess(
		h,
		processCommandLineInformation,
		nil,
		0,
		&size,
	)

	if size == 0 || size > 1024*1024 {
		return "", fmt.Errorf("invalid command line size")
	}

	buf := make([]byte, size)

	err := windows.NtQueryInformationProcess(
		h,
		processCommandLineInformation,
		unsafe.Pointer(&buf[0]),
		size,
		&size,
	)
	if err != nil {
		return "", err
	}

	if len(buf) < int(unsafe.Sizeof(windows.NTUnicodeString{})) {
		return "", fmt.Errorf("invalid command line buffer")
	}

	value := (*windows.NTUnicodeString)(
		unsafe.Pointer(&buf[0]),
	)

	if value.Length == 0 {
		return "", nil
	}

	start := uintptr(unsafe.Pointer(&buf[0]))
	end := start + uintptr(len(buf))
	ptr := uintptr(unsafe.Pointer(value.Buffer))

	if ptr < start || ptr >= end ||
		value.Length%2 != 0 ||
		uintptr(value.Length) > end-ptr {
		return "", fmt.Errorf("invalid command line pointer")
	}

	return windows.UTF16ToString(
		unsafe.Slice(value.Buffer, int(value.Length)/2),
	), nil
}

func browserProfileMatches(commandLine, profile string) bool {
	args, err := windows.DecomposeCommandLine(commandLine)
	if err != nil {
		return false
	}

	for _, arg := range args {
		const prefix = "--user-data-dir="

		if !strings.HasPrefix(arg, prefix) {
			continue
		}

		path := strings.TrimPrefix(arg, prefix)

		if !filepath.IsAbs(path) {
			continue
		}

		if strings.EqualFold(
			filepath.Clean(path),
			filepath.Clean(profile),
		) {
			return true
		}
	}

	return false
}

// browserProcessMatches verifies the executable and profile.
func browserProcessMatches(
	h windows.Handle,
	exePath, profile string,
) bool {
	buf := make([]uint16, 32768)
	size := uint32(len(buf))

	if err := windows.QueryFullProcessImageName(
		h, 0, &buf[0], &size,
	); err != nil {
		return false
	}

	image := windows.UTF16ToString(buf[:size])

	if !strings.EqualFold(
		filepath.Clean(image),
		filepath.Clean(exePath),
	) {
		return false
	}

	commandLine, err := browserCommandLine(h)
	if err != nil {
		return false
	}

	return browserProfileMatches(commandLine, profile)
}

// KillBrowserProcesses terminates matching browser processes.
// It does not remove or modify the persistent profile directory.
func KillBrowserProcesses(exePath, profile string) error {
	if !filepath.IsAbs(exePath) || !filepath.IsAbs(profile) {
		return fmt.Errorf("absolute executable and profile paths required")
	}

	deadline := time.Now().Add(5 * time.Second)
	quiet := 0

	for time.Now().Before(deadline) {
		count, err := killMatchingBrowserProcesses(
			exePath,
			profile,
		)

		if err != nil {
			return err
		}

		if count == 0 {
			quiet++

			if quiet >= 3 {
				return nil
			}
		} else {
			quiet = 0
		}

		time.Sleep(10 * time.Millisecond)
	}

	return fmt.Errorf("browser cleanup timed out")
}

func browserProcessCreation(h windows.Handle) (uint64, error) {
	var creation, exit, kernel, user windows.Filetime

	err := windows.GetProcessTimes(
		h, &creation, &exit, &kernel, &user,
	)
	if err != nil {
		return 0, err
	}

	return uint64(creation.HighDateTime)<<32 |
		uint64(creation.LowDateTime), nil
}

func killMatchingBrowserProcesses(
	exePath, profile string,
) (int, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(
		windows.TH32CS_SNAPPROCESS, 0,
	)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))

	entries := make([]browserTreeEntry, 0, 256)
	roots := make(map[uint32]uint64)
	handles := make(map[uint32]windows.Handle)

	defer func() {
		for _, h := range handles {
			windows.CloseHandle(h)
		}
	}()

	err = windows.Process32First(snapshot, &entry)

	for err == nil {
		pid := entry.ProcessID

		if pid != 0 {
			h, openErr := windows.OpenProcess(
				windows.PROCESS_QUERY_LIMITED_INFORMATION|
					windows.SYNCHRONIZE,
				false, pid,
			)

			if openErr == nil {
				created, timeErr := browserProcessCreation(h)

				if timeErr == nil && created != 0 {
					entries = append(entries, browserTreeEntry{
						PID:     pid,
						Parent:  entry.ParentProcessID,
						Created: created,
					})

					handles[pid] = h

					if strings.EqualFold(
						windows.UTF16ToString(entry.ExeFile[:]),
						filepath.Base(exePath),
					) && browserProcessMatches(h, exePath, profile) {
						roots[pid] = created
					}
				} else {
					windows.CloseHandle(h)
				}
			}
		}

		err = windows.Process32Next(snapshot, &entry)
	}

	if err != windows.ERROR_NO_MORE_FILES {
		return 0, err
	}

	selected := browserTreeMembers(entries, roots)

	if len(selected) == 0 {
		return 0, nil
	}

	count := 0

	// Terminate verified roots first, then their descendants.
	for pass := 0; pass < 2; pass++ {
		for pid, created := range selected {
			_, isRoot := roots[pid]

			if (pass == 0) != isRoot {
				continue
			}

			killed, killErr := terminateBrowserTreeMember(
				pid, created, handles[pid],
			)

			if killErr != nil {
				return count, killErr
			}

			if killed {
				count++
			}
		}
	}

	return count, nil
}

func terminateBrowserTreeMember(
	pid uint32,
	expectedCreation uint64,
	original windows.Handle,
) (bool, error) {
	state, err := windows.WaitForSingleObject(original, 0)

	if err != nil {
		return false, err
	}

	if state == windows.WAIT_OBJECT_0 {
		return false, nil
	}

	h, err := windows.OpenProcess(
		windows.PROCESS_QUERY_LIMITED_INFORMATION|
			windows.PROCESS_TERMINATE|
			windows.SYNCHRONIZE,
		false, pid,
	)

	if err != nil {
		state, waitErr := windows.WaitForSingleObject(original, 0)

		if waitErr == nil && state == windows.WAIT_OBJECT_0 {
			return false, nil
		}

		return false, fmt.Errorf("open PID %d: %w", pid, err)
	}

	defer windows.CloseHandle(h)

	created, err := browserProcessCreation(h)

	if err != nil {
		return false, err
	}

	if created != expectedCreation {
		return false, fmt.Errorf("PID %d identity changed", pid)
	}

	if err := windows.TerminateProcess(h, 1); err != nil {
		state, waitErr := windows.WaitForSingleObject(h, 1000)

		if waitErr == nil && state == windows.WAIT_OBJECT_0 {
			return false, nil
		}

		return false, fmt.Errorf("terminate PID %d: %w", pid, err)
	}

	state, err = windows.WaitForSingleObject(h, 2000)

	if err != nil {
		return false, err
	}

	if state != windows.WAIT_OBJECT_0 {
		return false, fmt.Errorf("PID %d did not exit", pid)
	}

	return true, nil
}
