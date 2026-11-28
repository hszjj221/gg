package session

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/hszjj221/gg/internal/atomicfile"
)

func createForkFile(dir string, header Header, records []entryRecord) (string, error) {
	for attempt := 0; attempt < 10; attempt++ {
		name := fmt.Sprintf("%s-fork-%s.jsonl", time.Now().UTC().Format("20060102T150405.000000000Z"), newID())
		path := filepath.Join(dir, name)
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		err = writeSession(file, header, records)
		if err == nil {
			err = file.Sync()
		}
		if err != nil {
			file.Close()
			_ = os.Remove(path)
			return "", err
		}
		if err := file.Close(); err != nil {
			_ = os.Remove(path)
			return "", err
		}
		return path, nil
	}
	return "", fmt.Errorf("could not allocate a fork session path")
}

func rewriteSession(path string, header Header, records []entryRecord) error {
	return atomicfile.Replace(context.Background(), path, atomicfile.Options{Mode: 0o600, Sync: true}, func(writer io.Writer) error {
		return writeSession(writer, header, records)
	})
}

func writeSession(file io.Writer, header Header, records []entryRecord) error {
	writer := bufio.NewWriter(file)
	if err := writeJSON(writer, header); err != nil {
		return err
	}
	for _, record := range records {
		if err := writeJSON(writer, record.value()); err != nil {
			return err
		}
	}
	return writer.Flush()
}

func writeJSON(writer io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = writer.Write(append(data, '\n'))
	return err
}

func writeJSONLine(file *os.File, value any) error {
	if err := writeJSON(file, value); err != nil {
		return err
	}
	return file.Sync()
}
