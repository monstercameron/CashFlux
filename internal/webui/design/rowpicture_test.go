// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"errors"
	"testing"
)

func TestPicturesAreReadAFewAtATime(t *testing.T) {
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	started, finish, done := make(chan string), make(chan struct{}), make(chan bool)
	picture := RowPicture{ID: "receipt", Load: func(_ context.Context, id string) (PickedFile, error) {
		started <- id
		<-finish
		return PickedFile{Name: id}, nil
	}}
	read := func() { _, ok := inTurn(ctx, picture); done <- ok }
	for range cap(pictureTurns) + 1 {
		go read()
	}
	for range cap(pictureTurns) {
		if id := <-started; id != "receipt" {
			t.Errorf("read %q", id)
		}
	}
	select {
	case <-started:
		t.Fatal("one more was read at the same time")
	default:
	}
	finish <- struct{}{}
	if !<-done {
		t.Error("the picture was read and is not shown")
	}
	<-started // the one that waited
	leave()
	close(finish)
	for range cap(pictureTurns) {
		if <-done {
			t.Error("a row that has gone shows its picture")
		}
	}
	if len(pictureTurns) != 0 {
		t.Error("a turn was not given back")
	}
}

func TestAPictureThatCannotBeRead(t *testing.T) {
	broken := RowPicture{Load: func(context.Context, string) (PickedFile, error) { return PickedFile{}, errors.New("gone") }}
	if _, ok := inTurn(t.Context(), broken); ok {
		t.Error("a file that could not be read is shown")
	}
}
