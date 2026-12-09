package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/encoder"
	"github.com/muktihari/fit/profile/factory"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/profile/untyped/fieldnum"
	"github.com/muktihari/fit/profile/untyped/mesgnum"
	"github.com/muktihari/fit/proto"
)

var errNoFileID = errors.New("the first FIT sequence has no file_id message")

// convert reads a FIT file from r and writes a copy to w.
// The copy names a Garmin Edge 530 as the device. All other data stays.
func convert(r io.Reader, w io.Writer) error {
	// Component expansion must stay off. Otherwise the decoder overwrites stored fields,
	// for example enhanced_speed with the value from speed.
	// The decoder writes a log line when it cannot keep a value, for example a developer field
	// without field_description. The tool must refuse such a file, because the output would lose data.
	var decoderLog strings.Builder
	dec := decoder.New(r, decoder.WithNoComponentExpansion(), decoder.WithLogWriter(&decoderLog))
	enc := encoder.New(w)
	for seq := 0; dec.Next(); seq++ {
		fit, err := dec.Decode()
		if err != nil {
			return fmt.Errorf("decode FIT sequence %d: %w", seq, err)
		}
		if decoderLog.Len() > 0 {
			return fmt.Errorf("decode FIT sequence %d: the decoder cannot keep all data: %s", seq, strings.TrimSpace(decoderLog.String()))
		}
		// The first sequence must have a file_id. A later sequence of a chained file can have none,
		// for example a sequence with HR messages only. The tool copies such a sequence unchanged.
		if !spoofDevice(fit) && seq == 0 {
			return errNoFileID
		}
		if err := enc.Encode(fit); err != nil {
			return fmt.Errorf("encode FIT sequence %d: %w", seq, err)
		}
	}
	return nil
}

// spoofDevice sets manufacturer and product of each file_id message in fit to Garmin Edge 530.
// It adds a field that is absent. It reports whether fit has a file_id message.
func spoofDevice(fit *proto.FIT) bool {
	var found bool
	for i := range fit.Messages {
		mesg := &fit.Messages[i]
		if mesg.Num != mesgnum.FileId {
			continue
		}
		found = true
		setField(mesg, fieldnum.FileIdManufacturer, proto.Uint16(uint16(typedef.ManufacturerGarmin)))
		setField(mesg, fieldnum.FileIdProduct, proto.Uint16(uint16(typedef.GarminProductEdge530)))
	}
	return found
}

// setField sets the value of the field num in mesg. It adds the field if it is absent.
func setField(mesg *proto.Message, num byte, v proto.Value) {
	if f := mesg.FieldByNum(num); f != nil {
		f.Value = v
	} else {
		mesg.Fields = append(mesg.Fields, factory.CreateField(mesg.Num, num).WithValue(v))
	}
}
