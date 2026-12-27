package output

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"

	"github.com/thedavidweng/canvas-cli/internal/canvas"
)

var jsonBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

// WriteJSON serializes an Envelope to the writer as JSON.
// When pretty is true the output is indented; otherwise it is compact.
func WriteJSON(w io.Writer, envelope *canvas.Envelope, pretty bool) error {
	buf, ok := jsonBufferPool.Get().(*bytes.Buffer)
	if !ok {
		buf = new(bytes.Buffer)
	}
	buf.Reset()

	enc := json.NewEncoder(buf)
	if pretty {
		enc.SetIndent("", "  ")
	}
	err := enc.Encode(envelope)
	if err == nil {
		_, err = w.Write(buf.Bytes())
	}

	tooLarge := buf.Cap() > 1<<20
	buf.Reset()
	if !tooLarge {
		jsonBufferPool.Put(buf)
	}
	return err
}
