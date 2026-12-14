package main

import (
	"errors"
	"fmt"
	"github.com/egoist/mygo/ui"
)

// Keep the formatter with the notice. A locale change can then refresh an
// existing error or confirmation without repeating the operation that made it.
type liveText struct{ render *ui.Signal[func() string] }

func newLiveText() *liveText {
	return &liveText{render: ui.NewSignalFunc[func() string](nil, nil)}
}

func (t *liveText) Get() string {
	if render := t.render.Get(); render != nil {
		return render()
	}
	return ""
}

func (t *liveText) Set(value string) {
	if value == "" {
		t.render.Set(nil)
		return
	}
	t.Show(func() string { return value })
}
func (t *liveText) Show(render func() string) { t.render.Set(render) }

type messageError func() string

func (e messageError) Error() string { return e() }

type formattedError struct {
	format func() string
	args   []any
}

func formatError(format func() string, args ...any) error {
	return formattedError{format, args}
}

func (e formattedError) Error() string { return fmt.Errorf(e.format(), e.args...).Error() }
func (e formattedError) Unwrap() error { return errors.Unwrap(fmt.Errorf(e.format(), e.args...)) }
