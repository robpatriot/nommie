package simulator

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// RecordReader reads back a record that Run wrote: its header, then its
// games one at a time, so that a record is never held in memory whole.
//
// It is strict about content and not about layout. A record is a stream of
// JSON values separated by white space; Run writes one to a line, but a
// reader needs no line breaks. A field that no header or game has is an
// error, so a record of another layout is refused rather than half read. A
// record is complete or refused: one cut short, with a gap, or with more
// games than its header counts is an error, since part of a seating cycle is
// not balanced.
type RecordReader struct {
	decoder *json.Decoder
	header  Header
	// due is the number of the next game to be read.
	due int
	// err is returned by every call once a game could not be read, and is
	// io.EOF once the last game has been.
	err error
}

// OpenRecord reads and checks the header of a record.
func OpenRecord(r io.Reader) (*RecordReader, error) {
	decoder := json.NewDecoder(r)
	var header Header
	if err := decodeObject(decoder, &header); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("header: the record is empty")
		}
		return nil, fmt.Errorf("header: %w", err)
	}
	if err := header.check(); err != nil {
		return nil, fmt.Errorf("header: %w", err)
	}
	return &RecordReader{decoder: decoder, header: header}, nil
}

// Header returns the record's header.
func (r *RecordReader) Header() Header {
	return r.header
}

// Next returns the next game, or io.EOF after the last game of a complete
// record. After an error, every later call returns an error.
func (r *RecordReader) Next() (Game, error) {
	if r.err != nil {
		return Game{}, r.err
	}
	game, err := r.read()
	if err != nil {
		r.err = err
		return Game{}, err
	}
	r.due++
	return game, nil
}

// read reads and checks the game that is due, or finds that the record ends
// after its last game.
func (r *RecordReader) read() (Game, error) {
	games := r.header.Games
	if r.due == games {
		var rest json.RawMessage
		if err := r.decoder.Decode(&rest); errors.Is(err, io.EOF) {
			return Game{}, io.EOF
		}
		return Game{}, fmt.Errorf("game %d: the record holds more than %d games", r.due, games)
	}
	var game Game
	if err := decodeObject(r.decoder, &game); err != nil {
		// A run stopped mid-write leaves its last game incomplete.
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Game{}, fmt.Errorf("game %d: the record was cut short: %d of %d games", r.due, r.due, games)
		}
		return Game{}, fmt.Errorf("game %d: %w", r.due, err)
	}
	if game.Number != r.due {
		return Game{}, fmt.Errorf("game %d: the record holds game %d in its place", r.due, game.Number)
	}
	return game, checkWinners(game)
}

// decodeObject decodes the next value of a stream into v, which it must
// match field for field. It returns io.EOF, unwrapped, at the end of the
// stream.
func decodeObject(decoder *json.Decoder, v any) error {
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	// A null decodes into a struct without error and would pass for an
	// object with every field zero.
	if len(raw) == 0 || raw[0] != '{' {
		return errors.New("the value is not a JSON object")
	}
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	return strict.Decode(v)
}
