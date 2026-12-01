package pipe

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/buf"
)

func TestUserRouteCanceledReaderPreservesPipe(t *testing.T) {
	for _, beforeRead := range []bool{false, true} {
		reader, writer := New(WithoutSizeLimit())
		cancel := make(chan struct{})
		if beforeRead {
			close(cancel)
		}
		done := make(chan error, 1)
		go func() { mb, err := reader.ReadMultiBufferDone(cancel); buf.ReleaseMulti(mb); done <- err }()
		if !beforeRead {
			close(cancel)
		}
		select {
		case err := <-done:
			if !errors.Is(err, io.EOF) {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("scoped read did not cancel")
		}
		if err := writer.WriteMultiBuffer(buf.MergeBytes(nil, []byte("next"))); err != nil {
			t.Fatal(err)
		}
		mb, err := reader.ReadMultiBuffer()
		if err != nil || string(mb[0].Bytes()) != "next" {
			t.Fatalf("retained pipe damaged: %v", err)
		}
		buf.ReleaseMulti(mb)
		reader.Interrupt()
		writer.Close()
	}
}
