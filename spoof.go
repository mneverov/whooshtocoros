package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/encoder"
	"github.com/muktihari/fit/profile/basetype"
	"github.com/muktihari/fit/profile/factory"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/profile/untyped/fieldnum"
	"github.com/muktihari/fit/profile/untyped/mesgnum"
	"github.com/muktihari/fit/proto"
)

var errNoFileID = errors.New("the first FIT sequence has no file_id message")

// convert reads a FIT file from r and writes a copy to w.
// The copy names a Garmin Edge 530 as the device, and it has the enhanced_* fields, for example enhanced_speed.
// All other data stays.
func convert(r io.Reader, w io.Writer) error {
	return convertWith(r, w, func(fit *proto.FIT) bool {
		for i := range fit.Messages {
			addEnhancedFields(&fit.Messages[i])
		}
		return spoofDevice(fit)
	})
}

// convertWith reads a FIT file from r, applies edit to each FIT sequence, and writes the result to w.
// edit reports whether the sequence has a file_id message.
func convertWith(r io.Reader, w io.Writer, edit func(*proto.FIT) bool) error {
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
		if !edit(fit) && seq == 0 {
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

// addEnhancedFields adds to mesg each enhanced_* field that the FIT profile defines as the component
// of a field in mesg, for example enhanced_speed from speed in a record.
// COROS Training Hub calculated no training load for a file with a Garmin device and without these fields.
// A field that mesg already has stays, also when its value is different.
// A source field with an invalid value adds no field, because the invalid value means "no data".
func addEnhancedFields(mesg *proto.Message) {
	// The loop does not visit the fields that it appends.
	for i := range len(mesg.Fields) {
		src := mesg.Fields[i]
		// In the FIT profile, each source field of an enhanced_* field has exactly one component.
		if len(src.Components) != 1 || !src.Value.Valid(src.BaseType) {
			continue
		}
		c := src.Components[0]
		if mesg.FieldByNum(c.FieldNum) != nil {
			continue
		}
		dst := factory.CreateField(mesg.Num, c.FieldNum)
		if !strings.HasPrefix(dst.Name, "enhanced_") {
			continue
		}
		var raw float64
		switch src.Value.Type() {
		case proto.TypeUint8: // for example respiration_rate
			raw = float64(src.Value.Uint8())
		case proto.TypeUint16: // for example speed and altitude
			raw = float64(src.Value.Uint16())
		default:
			continue
		}
		// The physical value is raw / scale - offset. The new raw value gives the same physical value.
		// Example: speed 7891 (scale 1000) gives enhanced_speed 7891 (scale 1000),
		// and respiration_rate 15 (scale 1) gives enhanced_respiration_rate 1500 (scale 100).
		v := math.Round((raw/c.Scale - c.Offset + dst.Offset) * dst.Scale)
		switch dst.BaseType {
		case basetype.Uint16: // for example enhanced_respiration_rate
			dst.Value = proto.Uint16(uint16(v))
		case basetype.Uint32: // for example enhanced_speed and enhanced_altitude
			dst.Value = proto.Uint32(uint32(v))
		default:
			continue
		}
		mesg.Fields = append(mesg.Fields, dst)
	}
}
