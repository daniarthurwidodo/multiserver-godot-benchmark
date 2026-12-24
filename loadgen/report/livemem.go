package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"mpbench/protocol/metrics"
)

// tailBytes is how much of the end of a metrics file the live reader looks at. One line is a few KB at most.
const tailBytes = 64 << 10

// NewestServerMemory returns the server memory of the newest metrics line in a run folder.
// It reads server.jsonl, or the server.jsonl.<i> files of a server with several processes, and merges
// the newest line of each like the report does. A missing or empty file gives 0.
func NewestServerMemory(dir string) (uint64, error) {
	paths, err := filepath.Glob(filepath.Join(dir, processFileGlob))
	if err != nil {
		return 0, err
	}
	sort.Strings(paths)
	if len(paths) == 0 {
		paths = []string{filepath.Join(dir, FileServer)}
	}
	var newest [][]metrics.Line
	for _, path := range paths {
		line, found, err := lastLine(path)
		if err != nil {
			return 0, err
		}
		if found {
			newest = append(newest, []metrics.Line{line})
		}
	}
	if len(newest) == 0 {
		return 0, nil
	}
	return mergeProcessLines(newest)[0].MemBytes, nil
}

// lastLine reads the end of a metrics file and parses its newest complete line.
// A file that does not exist, is empty, or has no complete line gives found = false.
func lastLine(path string) (metrics.Line, bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return metrics.Line{}, false, nil
	}
	if err != nil {
		return metrics.Line{}, false, err
	}
	defer file.Close()
	tail, err := readTail(file)
	if err != nil {
		return metrics.Line{}, false, err
	}
	lines := bytes.Split(tail, []byte("\n"))
	for index := len(lines) - 1; index >= 0; index-- {
		var line metrics.Line
		if json.Unmarshal(lines[index], &line) == nil {
			return line, true, nil
		}
	}
	return metrics.Line{}, false, nil
}

func readTail(file *os.File) ([]byte, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	start := max(info.Size()-tailBytes, 0)
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, err
	}
	return io.ReadAll(file)
}
