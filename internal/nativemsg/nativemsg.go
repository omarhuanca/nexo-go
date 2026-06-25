package nativemsg

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
)

const MaxMessageSize = 1 << 20

type Reader struct {
	r io.Reader
}

func NewReader(r io.Reader) *Reader {
	return &Reader{r: r}
}

func (rd *Reader) ReadMessage(v interface{}) error {
	var length uint32
	if err := binary.Read(rd.r, binary.LittleEndian, &length); err != nil {
		return err
	}
	if length == 0 {
		return fmt.Errorf("nativemsg: zero-length message")
	}
	if length > 8*MaxMessageSize {
		return fmt.Errorf("nativemsg: message too large (%d bytes)", length)
	}

	buf := make([]byte, length)
	if _, err := io.ReadFull(rd.r, buf); err != nil {
		return fmt.Errorf("nativemsg: short read: %w", err)
	}

	return json.Unmarshal(buf, v)
}

type Writer struct {
	w io.Writer
}

func NewWriter(w io.Writer) *Writer {
	return &Writer{w: w}
}

func (wr *Writer) WriteMessage(v interface{}) error {
	payload, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("nativemsg: marshal: %w", err)
	}
	if len(payload) > MaxMessageSize {
		return fmt.Errorf("nativemsg: outgoing message too large (%d bytes)", len(payload))
	}

	length := uint32(len(payload))
	if err := binary.Write(wr.w, binary.LittleEndian, length); err != nil {
		return fmt.Errorf("nativemsg: write length: %w", err)
	}
	if _, err := wr.w.Write(payload); err != nil {
		return fmt.Errorf("nativemsg: write payload: %w", err)
	}
	return nil
}
