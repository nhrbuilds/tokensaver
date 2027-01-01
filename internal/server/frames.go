package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"tokensaver/internal/inspect"
	"tokensaver/internal/lazyre"
)

// Accept common file:line, MSBuild, traceback and stack-frame formats. Only
// follow a literal path in the project, never a URL or a recursive file guess.
var frameLocation = lazyre.New(`(?:^|[[:space:]("])([[:alnum:]_@./+-]+[.][[:alnum:]]+)(?::(?:line[ ]+)?|[(]|",[ ]+line[ ]+|[ ]+on[ ]+line[ ]+|:[ ]+line[ ]+)([0-9]{1,9})\b`)

func localFrame(root *os.Root, path string) (string, bool) {
	for _, part := range strings.Split(path, "/") {
		if part == ".." {
			return "", false
		}
	}
	if filepath.IsAbs(path) {
		if !filepath.IsAbs(root.Name()) {
			return "", false
		}
		rel, err := filepath.Rel(root.Name(), path)
		if err != nil {
			return "", false
		}
		path = filepath.ToSlash(rel)
	}
	path = strings.TrimPrefix(path, "./")
	if !inspect.SourcePath(path) || visibleFile(root, path) != nil {
		return "", false
	}
	return filepath.FromSlash(path), true
}

// Resolve at most one hop from logs explicitly named in the task. Keep that
// exact log snapshot for rendering so paths and evidence cannot change apart.
func followFrames(ctx context.Context, root *os.Root, plans []selection, counts map[string]int, shared map[string][]byte) (int64, error) {
	var size int64
	sawLog := false
	for i := range plans {
		plan := &plans[i]
		plan.frames = map[string][]int{}
		explicit := plan.files
		total := 0
		for _, log := range explicit {
			if !isLog(log) {
				continue
			}
			if len(plan.locations[log]) != 0 {
				return 0, errors.New("follow locations requires a complete log, omit the line number")
			}
			sawLog = true
			data, ok := shared[log]
			if !ok {
				var err error
				data, err = inspect.ReadSource(ctx, root, log)
				if err != nil {
					return 0, err
				}
				if holdsCredential(string(data)) {
					return 0, errSensitive
				}
				shared[log] = data
				size += int64(len(data))
			}
			matches := frameLocation.FindAllSubmatchIndex(data, 1025)
			if len(matches) > 1024 {
				return 0, errors.New("too many log locations, narrow the input")
			}
			for _, m := range matches {
				if err := ctx.Err(); err != nil {
					return 0, err
				}
				num, _ := strconv.Atoi(string(data[m[4]:m[5]]))
				path, ok := localFrame(root, string(data[m[2]:m[3]]))
				if !ok || num < 1 || slices.Contains(plan.frames[path], num) {
					continue
				}
				named := slices.Contains(explicit, path)
				if named && len(plan.locations[path]) == 0 {
					// A plain mention covers all frames and must not be narrowed
					// to a declaration elsewhere in the file.
					plan.frames[path] = nil
					continue
				}
				total++
				if total > 64 {
					return 0, errors.New("more than 64 local source locations in one question")
				}
				if !named && len(plan.frames[path]) == 0 {
					counts[path]++
					if len(counts) > maxBatch {
						return 0, fmt.Errorf("log locations exceed the limit of %d files", maxBatch)
					}
					plan.files = append(plan.files, path)
				}
				plan.frames[path] = append(plan.frames[path], num)
			}
		}
	}
	if !sawLog {
		return 0, errors.New("follow locations requires a named .log, .out or .err file")
	}
	return size, nil
}
