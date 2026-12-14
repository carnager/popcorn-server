// Package nfoexport implements one checked NFO publication over a stream.
// The storage host supplies the library root, never the caller.
package nfoexport

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const maxSize = 32 << 20

type Request struct {
	Media string
	File  string
}
type status struct {
	Digest  string
	Missing bool
}
type result struct {
	Conflict bool
	Saved    string
}

func Digest(data string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(data))) }

var ErrConflict = errors.New("NFO changed during remote publication")

func inspect(dir *os.Root, name string) (status, error) {
	info, err := dir.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return status{Digest: Digest(""), Missing: true}, nil
	}
	if err != nil {
		return status{}, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return status{}, errors.New("invalid NFO destination")
	}
	f, err := dir.Open(name)
	if err != nil {
		return status{}, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, maxSize+1))
	if err != nil {
		return status{}, err
	}
	if n > maxSize {
		return status{}, errors.New("NFO exceeds size limit")
	}
	return status{Digest: fmt.Sprintf("%x", h.Sum(nil))}, nil
}

func Serve(root string, in io.Reader, out io.Writer) error {
	dec := json.NewDecoder(io.LimitReader(in, 6*maxSize+65536))
	enc := json.NewEncoder(out)
	var req Request
	if err := dec.Decode(&req); err != nil {
		return err
	}
	if !filepath.IsLocal(req.File) || !filepath.IsLocal(req.Media) || !strings.EqualFold(filepath.Ext(req.File), ".nfo") ||
		filepath.Clean(req.Media) == filepath.Clean(req.File) {
		return errors.New("invalid relative paths")
	}
	lib, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer lib.Close()
	if st, err := lib.Stat(req.Media); err != nil || !st.Mode().IsRegular() {
		return errors.New("missing media")
	}
	dir, err := lib.OpenRoot(filepath.Dir(req.File))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(req.File)
	before, err := inspect(dir, name)
	if err != nil {
		return err
	}
	if err := enc.Encode(before); err != nil {
		return err
	}
	var target string
	if err := dec.Decode(&target); err != nil {
		return err
	}
	if target == "" {
		return enc.Encode(result{Saved: before.Digest})
	}
	if len(target) > maxSize {
		return errors.New("NFO exceeds size limit")
	}
	tmp := ".popcorn-" + rand.Text() + ".tmp"
	f, err := dir.OpenFile(tmp, os.O_EXCL|os.O_WRONLY|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	mode := os.FileMode(0644)
	if st, err := dir.Stat(name); err == nil {
		mode = st.Mode().Perm()
	}
	_, err = f.WriteString(target)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	current, err := inspect(dir, name)
	if err != nil {
		return err
	}
	if current != before {
		return enc.Encode(result{Conflict: true})
	}
	if before.Missing {
		err = dir.Link(tmp, name)
	} else {
		err = dir.Rename(tmp, name)
	}
	if errors.Is(err, os.ErrExist) {
		return enc.Encode(result{Conflict: true})
	}
	if err != nil {
		return err
	}
	return enc.Encode(result{Saved: Digest(target)})
}

// Publish uses a configured host alias and a constant command. Only digests
// cross the pipe before popcornd authorizes the write and records its intent.
func Publish(ctx context.Context, host string, req Request, target string, authorize func(string) error) error {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \n\t\r") || target == "" || len(target) > maxSize {
		return errors.New("invalid NFO helper configuration or document")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ssh", "-T", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oConnectTimeout=8", host, "popcorn-nfo-export")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() {
		stdin.Close()
		if cmd.ProcessState == nil {
			cancel()
			cmd.Wait()
		}
	}()
	if err = Exchange(stdout, stdin, req, target, authorize); err != nil {
		return err
	}
	stdin.Close()
	return cmd.Wait()
}

// Exchange runs the same digest, authorization and acknowledgement protocol on both transports.
func Exchange(stdout io.Reader, stdin io.Writer, req Request, target string, authorize func(string) error) error {
	if target == "" || len(target) > maxSize {
		return errors.New("invalid NFO document")
	}
	var err error
	enc := json.NewEncoder(stdin)
	dec := json.NewDecoder(io.LimitReader(stdout, 4096))
	if err = enc.Encode(req); err != nil {
		return err
	}
	var before status
	if err = dec.Decode(&before); err != nil {
		return fmt.Errorf("NFO helper unavailable: %w", err)
	}
	if len(before.Digest) != 64 {
		return errors.New("invalid NFO helper response")
	}
	want := Digest(target)
	if before.Digest == want {
		target = ""
	} else if err = authorize(before.Digest); err != nil {
		return err
	}
	if err = enc.Encode(target); err != nil {
		return err
	}
	var reply result
	if err = dec.Decode(&reply); err != nil {
		return fmt.Errorf("NFO helper missing acknowledgement: %w", err)
	}
	if reply.Conflict {
		return ErrConflict
	}
	if reply.Saved != want {
		return errors.New("unexpected NFO acknowledgement")
	}
	return nil
}
