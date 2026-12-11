package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"maps"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/muktihari/fit/decoder"
	"github.com/muktihari/fit/encoder"
	"github.com/muktihari/fit/kit/hash/crc16"
	"github.com/muktihari/fit/profile/basetype"
	"github.com/muktihari/fit/profile/factory"
	"github.com/muktihari/fit/profile/typedef"
	"github.com/muktihari/fit/profile/untyped/fieldnum"
	"github.com/muktihari/fit/profile/untyped/mesgnum"
	"github.com/muktihari/fit/proto"
)

// mfgMesgNum is a manufacturer-specific message number. The library profile does not know it.
const mfgMesgNum = mesgnum.MfgRangeMin + 1

// field returns a profile field of the message mesgNum with the value v.
func field(mesgNum typedef.MesgNum, num byte, v proto.Value) proto.Field {
	f := factory.CreateField(mesgNum, num)
	f.Value = v
	return f
}

// unknownField returns a field that the library profile does not know.
func unknownField(num byte, bt basetype.BaseType, v proto.Value) proto.Field {
	f := factory.CreateField(mfgMesgNum, num)
	f.BaseType = bt
	f.Type = 0
	f.Value = v
	return f
}

func fileIDMesg(fields ...proto.Field) proto.Message {
	return proto.Message{Num: mesgnum.FileId, Fields: fields}
}

// defaultFileIDMesg returns a file_id as MyWhoosh writes it.
func defaultFileIDMesg() proto.Message {
	return fileIDMesg(
		field(mesgnum.FileId, fieldnum.FileIdType, proto.Uint8(uint8(typedef.FileActivity))),
		field(mesgnum.FileId, fieldnum.FileIdManufacturer, proto.Uint16(331)),
		field(mesgnum.FileId, fieldnum.FileIdProduct, proto.Uint16(3570)),
		field(mesgnum.FileId, fieldnum.FileIdSerialNumber, proto.Uint32(3313379353)),
		field(mesgnum.FileId, fieldnum.FileIdTimeCreated, proto.Uint32(1100000000)),
	)
}

// syntheticMesgs returns the messages of a small activity after the given file_id.
// The messages contain an unknown field, different speed and enhanced_speed values,
// an unknown message, and a developer field.
func syntheticMesgs(fileID ...proto.Message) []proto.Message {
	mesgs := append([]proto.Message{}, fileID...)
	return append(mesgs,
		proto.Message{Num: mesgnum.DeveloperDataId, Fields: []proto.Field{
			field(mesgnum.DeveloperDataId, fieldnum.DeveloperDataIdApplicationId,
				proto.SliceUint8([]uint8{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16})),
			field(mesgnum.DeveloperDataId, fieldnum.DeveloperDataIdDeveloperDataIndex, proto.Uint8(0)),
		}},
		proto.Message{Num: mesgnum.FieldDescription, Fields: []proto.Field{
			field(mesgnum.FieldDescription, fieldnum.FieldDescriptionDeveloperDataIndex, proto.Uint8(0)),
			field(mesgnum.FieldDescription, fieldnum.FieldDescriptionFieldDefinitionNumber, proto.Uint8(0)),
			field(mesgnum.FieldDescription, fieldnum.FieldDescriptionFitBaseTypeId, proto.Uint8(uint8(basetype.Uint16))),
			field(mesgnum.FieldDescription, fieldnum.FieldDescriptionFieldName, proto.String("Test")),
		}},
		proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
			field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
			field(mesgnum.Record, fieldnum.RecordHeartRate, proto.Uint8(120)),
			unknownField(200, basetype.Uint16, proto.Uint16(777)),
		}},
		proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
			field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000002)),
			field(mesgnum.Record, fieldnum.RecordSpeed, proto.Uint16(5000)),
			field(mesgnum.Record, fieldnum.RecordEnhancedSpeed, proto.Uint32(5123)),
		}},
		proto.Message{Num: mfgMesgNum, Fields: []proto.Field{
			unknownField(0, basetype.Uint32, proto.Uint32(42)),
		}},
		proto.Message{
			Num: mesgnum.Session,
			Fields: []proto.Field{
				field(mesgnum.Session, fieldnum.SessionTimestamp, proto.Uint32(1100000003)),
				field(mesgnum.Session, fieldnum.SessionSport, proto.Uint8(uint8(typedef.SportCycling))),
			},
			DeveloperFields: []proto.DeveloperField{{Num: 0, DeveloperDataIndex: 0, Value: proto.Uint16(321)}},
		},
	)
}

func syntheticFIT(mesgs []proto.Message) *proto.FIT {
	return &proto.FIT{
		FileHeader: proto.FileHeader{ProtocolVersion: proto.V2, ProfileVersion: 21158},
		Messages:   mesgs,
	}
}

// encodeFIT returns the bytes of a FIT file with one sequence for each element of fits.
func encodeFIT(t *testing.T, fits ...*proto.FIT) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := encoder.New(&buf)
	for _, fit := range fits {
		if err := enc.Encode(fit); err != nil {
			t.Fatalf("encode test input: %v", err)
		}
	}
	return buf.Bytes()
}

// decodeFIT decodes all sequences of b without component expansion.
// The decoder checks the CRC by default. Thus each test that decodes an output with decodeFIT also checks its CRC.
func decodeFIT(t *testing.T, b []byte) []*proto.FIT {
	t.Helper()
	var fits []*proto.FIT
	dec := decoder.New(bytes.NewReader(b), decoder.WithNoComponentExpansion())
	for dec.Next() {
		fit, err := dec.Decode()
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		fits = append(fits, fit)
	}
	return fits
}

func convertBytes(t *testing.T, in []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := convert(bytes.NewReader(in), &out); err != nil {
		t.Fatalf("convert: %v", err)
	}
	return out.Bytes()
}

type testField struct {
	Num      byte
	BaseType basetype.BaseType
	Value    any
}

type testDevField struct {
	Num, DeveloperDataIndex byte
	Value                   any
}

func fieldsOf(m proto.Message) []testField {
	var fs []testField
	for _, f := range m.Fields {
		fs = append(fs, testField{f.Num, f.BaseType, f.Value.Any()})
	}
	return fs
}

func devFieldsOf(m proto.Message) []testDevField {
	var fs []testDevField
	for _, f := range m.DeveloperFields {
		fs = append(fs, testDevField{f.Num, f.DeveloperDataIndex, f.Value.Any()})
	}
	return fs
}

// addedEnhancedFields returns the numbers of the enhanced_* fields that out has and in does not have.
func addedEnhancedFields(in, out proto.Message) map[byte]bool {
	added := map[byte]bool{}
	for _, f := range out.Fields {
		if strings.HasPrefix(f.Name, "enhanced_") && in.FieldByNum(f.Num) == nil {
			added[f.Num] = true
		}
	}
	return added
}

// assertKeepsData applies the fidelity comparison rule of the plan.
// It compares the header versions, the sequences, the message order, and all messages except file_id.
// It ignores the enhanced_* fields that convert adds. TestConvertAddsEnhancedFields checks their values.
func assertKeepsData(t *testing.T, in, out []byte) {
	t.Helper()
	inFITs, outFITs := decodeFIT(t, in), decodeFIT(t, out)
	if len(inFITs) != len(outFITs) {
		t.Fatalf("sequences: got %d, want %d", len(outFITs), len(inFITs))
	}
	for s := range inFITs {
		inH, outH := inFITs[s].FileHeader, outFITs[s].FileHeader
		if outH.ProtocolVersion != inH.ProtocolVersion || outH.ProfileVersion != inH.ProfileVersion {
			t.Errorf("sequence %d: header versions: got protocol %v profile %d, want protocol %v profile %d",
				s, outH.ProtocolVersion, outH.ProfileVersion, inH.ProtocolVersion, inH.ProfileVersion)
		}
		inM, outM := inFITs[s].Messages, outFITs[s].Messages
		if len(inM) != len(outM) {
			t.Fatalf("sequence %d: messages: got %d, want %d", s, len(outM), len(inM))
		}
		for i := range inM {
			if outM[i].Num != inM[i].Num {
				t.Fatalf("sequence %d, message %d: num: got %v, want %v", s, i, outM[i].Num, inM[i].Num)
			}
			if inM[i].Num == mesgnum.FileId {
				continue
			}
			added := addedEnhancedFields(inM[i], outM[i])
			kept := outM[i]
			kept.Fields = slices.DeleteFunc(slices.Clone(kept.Fields), func(f proto.Field) bool { return added[f.Num] })
			if got, want := fieldsOf(kept), fieldsOf(inM[i]); !reflect.DeepEqual(got, want) {
				t.Errorf("sequence %d, message %d (%v): fields:\ngot  %+v\nwant %+v", s, i, inM[i].Num, got, want)
			}
			if got, want := devFieldsOf(outM[i]), devFieldsOf(inM[i]); !reflect.DeepEqual(got, want) {
				t.Errorf("sequence %d, message %d (%v): developer fields:\ngot  %+v\nwant %+v", s, i, inM[i].Num, got, want)
			}
		}
	}
}

// readSample returns the content of a sample file. The test skips if the file is absent.
func readSample(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		t.Skipf("sample file %s is absent", name)
	case err != nil:
		t.Fatal(err)
	}
	return b
}

func TestConvertKeepsData(t *testing.T) {
	in := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg())))
	out := convertBytes(t, in)
	assertKeepsData(t, in, out)

	// The comparison above passes also if the decoder drops data on the two sides.
	// Thus the test checks that the special data is in the output.
	var unknownFields, unknownMesgs, devFields int
	for _, m := range decodeFIT(t, out)[0].Messages {
		switch {
		case m.Num == mesgnum.Record && m.FieldValueByNum(200).Uint16() == 777:
			unknownFields++
		case m.Num == mfgMesgNum && m.FieldValueByNum(0).Uint32() == 42:
			unknownMesgs++
		case m.Num == mesgnum.Session && len(m.DeveloperFields) == 1 && m.DeveloperFields[0].Value.Uint16() == 321:
			devFields++
		}
	}
	if unknownFields != 1 || unknownMesgs != 1 || devFields != 1 {
		t.Errorf("got %d unknown fields, %d unknown messages, %d developer fields, want 1 of each",
			unknownFields, unknownMesgs, devFields)
	}
}

// The default decoder overwrites a stored enhanced_speed with the value that it expands from speed.
// This test makes sure that the two stored values stay different.
func TestConvertKeepsStoredSpeedAndEnhancedSpeed(t *testing.T) {
	in := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg())))
	out := decodeFIT(t, convertBytes(t, in))
	if len(out) != 1 {
		t.Fatalf("sequences: got %d, want 1", len(out))
	}
	var found bool
	for _, m := range out[0].Messages {
		speed := m.FieldValueByNum(fieldnum.RecordSpeed)
		if m.Num != mesgnum.Record || !speed.Valid(basetype.Uint16) {
			continue
		}
		found = true
		if got := speed.Uint16(); got != 5000 {
			t.Errorf("speed: got %d, want 5000", got)
		}
		if got := m.FieldValueByNum(fieldnum.RecordEnhancedSpeed).Uint32(); got != 5123 {
			t.Errorf("enhanced_speed: got %d, want 5123", got)
		}
	}
	if !found {
		t.Fatal("no record with speed in the output")
	}
}

func TestConvertKeepsSampleData(t *testing.T) {
	in := readSample(t, "testdata/1-before.fit")
	assertKeepsData(t, in, convertBytes(t, in))
}

// setProtocolV1 changes the protocol version in the header of a single-sequence file to 1.0.
// It calculates the header CRC and the file CRC again, so that only the version is wrong.
func setProtocolV1(b []byte) []byte {
	b = bytes.Clone(b)
	b[1] = byte(proto.V1)
	h := crc16.New()
	h.Write(b[:12])
	binary.LittleEndian.PutUint16(b[12:14], h.Sum16())
	h = crc16.New()
	h.Write(b[14 : len(b)-2])
	binary.LittleEndian.PutUint16(b[len(b)-2:], h.Sum16())
	return b
}

func TestConvertErrors(t *testing.T) {
	valid := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg())))
	wrongCRC := bytes.Clone(valid)
	wrongCRC[len(wrongCRC)-1] ^= 0xFF

	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"not a FIT file", []byte("this is not a FIT file"), decoder.ErrNotFITFile},
		{"empty input", nil, io.EOF},
		{"wrong CRC", wrongCRC, decoder.ErrCRCChecksumMismatch},
		{"protocol 1.0 with developer fields", setProtocolV1(valid), proto.ErrProtocolViolation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := convert(bytes.NewReader(tt.in), &bytes.Buffer{})
			switch {
			case err == nil:
				t.Fatal("got no error")
			case !errors.Is(err, tt.want):
				t.Fatalf("got error %v, want %v", err, tt.want)
			}
		})
	}
}

// fileIDs returns the fields of each file_id in each sequence of b, keyed by the field number.
func fileIDs(t *testing.T, b []byte) [][]map[byte]any {
	t.Helper()
	var seqs [][]map[byte]any
	for _, fit := range decodeFIT(t, b) {
		var ids []map[byte]any
		for _, m := range fit.Messages {
			if m.Num != mesgnum.FileId {
				continue
			}
			fs := map[byte]any{}
			for _, f := range m.Fields {
				fs[f.Num] = f.Value.Any()
			}
			ids = append(ids, fs)
		}
		seqs = append(seqs, ids)
	}
	return seqs
}

// spoofed returns the expected file_id after the change of want.
func spoofed(want map[byte]any) map[byte]any {
	got := maps.Clone(want)
	got[fieldnum.FileIdManufacturer] = uint16(typedef.ManufacturerGarmin)
	got[fieldnum.FileIdProduct] = uint16(typedef.GarminProductEdge530)
	return got
}

// assertSpoofed checks that each file_id of out is the file_id of in with the device change.
func assertSpoofed(t *testing.T, in, out []byte) {
	t.Helper()
	inIDs, outIDs := fileIDs(t, in), fileIDs(t, out)
	var want [][]map[byte]any
	for _, ids := range inIDs {
		var seq []map[byte]any
		for _, id := range ids {
			seq = append(seq, spoofed(id))
		}
		want = append(want, seq)
	}
	if !reflect.DeepEqual(outIDs, want) {
		t.Errorf("file_id:\ngot  %v\nwant %v", outIDs, want)
	}
}

func TestConvertSetsDevice(t *testing.T) {
	tests := []struct {
		name   string
		fileID proto.Message
	}{
		{"manufacturer and product present", defaultFileIDMesg()},
		{"manufacturer absent", withoutFields(defaultFileIDMesg(), fieldnum.FileIdManufacturer)},
		{"product absent", withoutFields(defaultFileIDMesg(), fieldnum.FileIdProduct)},
		{"manufacturer and product absent", withoutFields(defaultFileIDMesg(), fieldnum.FileIdManufacturer, fieldnum.FileIdProduct)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := encodeFIT(t, syntheticFIT(syntheticMesgs(tt.fileID)))
			out := convertBytes(t, in)
			assertSpoofed(t, in, out)
			assertKeepsData(t, in, out)
		})
	}
}

// withoutFields returns m without the fields nums.
func withoutFields(m proto.Message, nums ...byte) proto.Message {
	for _, num := range nums {
		m.RemoveFieldByNum(num)
	}
	return m
}

func TestConvertSetsDeviceInEachFileIDOfASequence(t *testing.T) {
	in := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg(), defaultFileIDMesg())))
	out := convertBytes(t, in)
	if got := len(fileIDs(t, out)[0]); got != 2 {
		t.Fatalf("file_id messages: got %d, want 2", got)
	}
	assertSpoofed(t, in, out)
	assertKeepsData(t, in, out)
}

func TestConvertSetsDeviceInChainedSequences(t *testing.T) {
	tests := []struct {
		name   string
		second []proto.Message
	}{
		{"file_id in each sequence", syntheticMesgs(defaultFileIDMesg())},
		// A chained file can have a later sequence without file_id, for example with HR messages only.
		{"no file_id in the second sequence", syntheticMesgs()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := encodeFIT(t, syntheticFIT(syntheticMesgs(defaultFileIDMesg())), syntheticFIT(tt.second))
			out := convertBytes(t, in)
			assertSpoofed(t, in, out)
			assertKeepsData(t, in, out)
		})
	}
}

func TestConvertNoFileIDInFirstSequence(t *testing.T) {
	in := encodeFIT(t, syntheticFIT(syntheticMesgs()))
	var out bytes.Buffer
	if err := convert(bytes.NewReader(in), &out); !errors.Is(err, errNoFileID) {
		t.Fatalf("got error %v, want %v", err, errNoFileID)
	}
}

// fieldMaps returns, for each message of each sequence of b, the field values keyed by the field number.
// The developer fields have the keys 1000 + field number. The maps ignore the field order,
// because fitfiletools.com writes the fields in a different order.
func fieldMaps(t *testing.T, b []byte) [][]map[int]any {
	t.Helper()
	var seqs [][]map[int]any
	for _, fit := range decodeFIT(t, b) {
		var mesgs []map[int]any
		for _, m := range fit.Messages {
			fs := map[int]any{-1: m.Num}
			for _, f := range m.Fields {
				fs[int(f.Num)] = f.Value.Any()
			}
			for _, f := range m.DeveloperFields {
				fs[1000+int(f.Num)] = f.Value.Any()
			}
			mesgs = append(mesgs, fs)
		}
		seqs = append(seqs, mesgs)
	}
	return seqs
}

// COROS Training Hub calculated the training load for the fitfiletools.com output.
// Thus the output for the sample must have the same messages and field values.
// Only the header and the field order can be different.
func TestConvertMatchesReference(t *testing.T) {
	in := readSample(t, "testdata/1-before.fit")
	ref := readSample(t, "testdata/1-after.fit")
	got, want := fieldMaps(t, convertBytes(t, in)), fieldMaps(t, ref)
	if len(got) != 1 || len(want) != 1 {
		t.Fatalf("sequences: got %d, want %d, want 1 in each", len(got), len(want))
	}
	if len(got[0]) != len(want[0]) {
		t.Fatalf("messages: got %d, want %d", len(got[0]), len(want[0]))
	}
	var diffs int
	for i := range want[0] {
		if reflect.DeepEqual(got[0][i], want[0][i]) {
			continue
		}
		// The test shows the first 5 different messages only, because a systematic error can affect each record.
		if diffs++; diffs <= 5 {
			t.Errorf("message %d:\ngot  %v\nwant %v", i, got[0][i], want[0][i])
		}
	}
	if diffs > 5 {
		t.Errorf("%d messages are different", diffs)
	}
}

// The other sample tests decode the input and the output with the same decoder.
// Thus they cannot see data that the decoder drops on the two sides. This test compares the bytes.
// The added enhanced_* fields move all bytes after the first definition that gets a field.
// Thus the test converts with the device change only, so that it checks the decode and the encode.
func TestConvertChangesOnlyDeviceBytesOfSample(t *testing.T) {
	in := readSample(t, "testdata/1-before.fit")
	var buf bytes.Buffer
	if err := convertWith(bytes.NewReader(in), &buf, spoofDevice); err != nil {
		t.Fatalf("convert: %v", err)
	}
	out := buf.Bytes()
	if len(out) != len(in) {
		t.Fatalf("length: got %d, want %d", len(out), len(in))
	}
	var diff []int
	for i := range in {
		if in[i] != out[i] {
			diff = append(diff, i)
		}
	}
	// The manufacturer and product values of file_id are two adjacent uint16 values: 4 contiguous bytes.
	// The file CRC is the last 2 bytes of the file.
	n := len(in)
	switch {
	case len(diff) != 6:
		t.Fatalf("different bytes at %v, want 6 bytes", diff)
	case diff[4] != n-2 || diff[5] != n-1:
		t.Errorf("different bytes at %v, want the file CRC at %d and %d as the last 2", diff, n-2, n-1)
	case diff[3]-diff[0] != 3:
		t.Errorf("different bytes at %v, want 4 contiguous bytes for manufacturer and product", diff)
	}
}

// noValidation is an encoder.MessageValidator that accepts each message.
// With it, a test can encode a file that the default validator refuses.
type noValidation struct{}

func (noValidation) Validate(*proto.Message) error { return nil }
func (noValidation) Reset()                        {}

func TestConvertRefusesDataThatTheDecoderDrops(t *testing.T) {
	// The session has a developer field, but the file has no field_description for it.
	// The decoder drops such a field and writes only a log line.
	mesgs := syntheticMesgs(defaultFileIDMesg())
	mesgs = slices.DeleteFunc(mesgs, func(m proto.Message) bool { return m.Num == mesgnum.FieldDescription })
	var buf bytes.Buffer
	if err := encoder.New(&buf, encoder.WithMessageValidator(noValidation{})).Encode(syntheticFIT(mesgs)); err != nil {
		t.Fatalf("encode test input: %v", err)
	}

	var out bytes.Buffer
	err := convert(bytes.NewReader(buf.Bytes()), &out)
	switch {
	case err == nil:
		t.Fatal("got no error")
	case !strings.Contains(err.Error(), "Can't interpret developer field"):
		t.Errorf("got error %q, want the log text of the decoder", err)
	}
	if out.Len() != 0 {
		t.Errorf("output: got %d bytes, want none", out.Len())
	}
}

func TestConvertAddsEnhancedFields(t *testing.T) {
	tests := []struct {
		name string
		mesg proto.Message
		// want has the expected value of each enhanced_* field. A nil value means that the field must be absent.
		want map[byte]any
	}{
		{
			// The scale and the offset are the same, so the raw value stays.
			name: "record speed and altitude",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordSpeed, proto.Uint16(7891)),
				field(mesgnum.Record, fieldnum.RecordAltitude, proto.Uint16(2536)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedSpeed: uint32(7891), fieldnum.RecordEnhancedAltitude: uint32(2536)},
		},
		{
			// 8024 / 1000 * 1000 is 8023.999… in float64. A conversion that truncates gives 8023.
			name: "record speed with a float rounding error",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordSpeed, proto.Uint16(8024)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedSpeed: uint32(8024)},
		},
		{
			// respiration_rate has the scale 1, enhanced_respiration_rate has the scale 100.
			name: "record respiration rate",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordRespirationRate, proto.Uint8(15)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedRespirationRate: uint16(1500)},
		},
		{
			// An invalid value means "no data". An enhanced field with a value would state data that does not exist.
			name: "record with invalid speed",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordSpeed, proto.Uint16(basetype.Uint16Invalid)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedSpeed: nil},
		},
		{
			// A stored enhanced field can have a different value from the base field. It stays.
			name: "record with stored enhanced_speed",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordSpeed, proto.Uint16(5000)),
				field(mesgnum.Record, fieldnum.RecordEnhancedSpeed, proto.Uint32(5123)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedSpeed: uint32(5123)},
		},
		{
			name: "record without speed",
			mesg: proto.Message{Num: mesgnum.Record, Fields: []proto.Field{
				field(mesgnum.Record, fieldnum.RecordTimestamp, proto.Uint32(1100000001)),
				field(mesgnum.Record, fieldnum.RecordHeartRate, proto.Uint8(120)),
			}},
			want: map[byte]any{fieldnum.RecordEnhancedSpeed: nil, fieldnum.RecordEnhancedAltitude: nil},
		},
		{
			name: "lap speed",
			mesg: proto.Message{Num: mesgnum.Lap, Fields: []proto.Field{
				field(mesgnum.Lap, fieldnum.LapTimestamp, proto.Uint32(1100000002)),
				field(mesgnum.Lap, fieldnum.LapAvgSpeed, proto.Uint16(7891)),
				field(mesgnum.Lap, fieldnum.LapMaxSpeed, proto.Uint16(9182)),
			}},
			want: map[byte]any{fieldnum.LapEnhancedAvgSpeed: uint32(7891), fieldnum.LapEnhancedMaxSpeed: uint32(9182)},
		},
		{
			name: "session speed and altitude",
			mesg: proto.Message{Num: mesgnum.Session, Fields: []proto.Field{
				field(mesgnum.Session, fieldnum.SessionTimestamp, proto.Uint32(1100000003)),
				field(mesgnum.Session, fieldnum.SessionAvgSpeed, proto.Uint16(8576)),
				field(mesgnum.Session, fieldnum.SessionMinAltitude, proto.Uint16(2500)),
			}},
			want: map[byte]any{fieldnum.SessionEnhancedAvgSpeed: uint32(8576), fieldnum.SessionEnhancedMinAltitude: uint32(2500)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := encodeFIT(t, syntheticFIT([]proto.Message{defaultFileIDMesg(), tt.mesg}))
			out := convertBytes(t, in)
			assertKeepsData(t, in, out)
			m := decodeFIT(t, out)[0].Messages[1]
			for num, want := range tt.want {
				f := m.FieldByNum(num)
				switch {
				case want == nil && f != nil:
					t.Errorf("field %d: got %v, want no field", num, f.Value.Any())
				case want == nil:
				case f == nil:
					t.Errorf("field %d: got no field, want %v", num, want)
				case f.Value.Any() != want:
					t.Errorf("field %d: got %v (%T), want %v (%T)", num, f.Value.Any(), f.Value.Any(), want, want)
				}
			}
		})
	}
}
