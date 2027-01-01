// Package lazyre defers compiling package-level regular expressions until first
// use, so that a command pays only for the patterns it runs.
package lazyre

import (
	"regexp"
	"sync"
)

// Regexp is a regular expression compiled on first use.
type Regexp struct {
	pattern string
	once    sync.Once
	re      *regexp.Regexp
}

var all []*Regexp

// New declares a pattern. Call it only from package-level variable
// declarations, so that CompileAll can check every pattern in a test.
func New(pattern string) *Regexp {
	r := &Regexp{pattern: pattern}
	all = append(all, r)
	return r
}

// CompileAll compiles every declared pattern and panics on an invalid one.
func CompileAll() {
	for _, r := range all {
		r.Regexp()
	}
}

// Regexp returns the compiled expression.
func (r *Regexp) Regexp() *regexp.Regexp {
	r.once.Do(func() { r.re = regexp.MustCompile(r.pattern) })
	return r.re
}

// The methods below forward to the regexp.Regexp method of the same name.

func (r *Regexp) FindAllSubmatchIndex(b []byte, n int) [][]int {
	return r.Regexp().FindAllSubmatchIndex(b, n)
}

func (r *Regexp) FindIndex(b []byte) []int {
	return r.Regexp().FindIndex(b)
}

func (r *Regexp) FindStringSubmatch(s string) []string {
	return r.Regexp().FindStringSubmatch(s)
}

func (r *Regexp) FindStringSubmatchIndex(s string) []int {
	return r.Regexp().FindStringSubmatchIndex(s)
}

func (r *Regexp) FindSubmatchIndex(b []byte) []int {
	return r.Regexp().FindSubmatchIndex(b)
}

func (r *Regexp) Match(b []byte) bool {
	return r.Regexp().Match(b)
}

func (r *Regexp) MatchString(s string) bool {
	return r.Regexp().MatchString(s)
}

func (r *Regexp) ReplaceAll(src, repl []byte) []byte {
	return r.Regexp().ReplaceAll(src, repl)
}

func (r *Regexp) ReplaceAllString(src, repl string) string {
	return r.Regexp().ReplaceAllString(src, repl)
}

func (r *Regexp) ReplaceAllStringFunc(src string, repl func(string) string) string {
	return r.Regexp().ReplaceAllStringFunc(src, repl)
}

func (r *Regexp) Split(s string, n int) []string {
	return r.Regexp().Split(s, n)
}
