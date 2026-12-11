# Spoof FIT Device

**Summary:** `whooshtocoros` is a Go CLI that reads one MyWhoosh `.fit` file and writes a copy that identifies a Garmin Edge 530 as the recording device. COROS Training Hub then calculates the training load for the activity. All other data stays the same.

## Overview

- MyWhoosh records bike activities as FIT files with cadence, distance, time, heart rate, and power.
- COROS Training Hub imports these files, but it does not calculate the training load. The reported cause is that the device data in the `file_id` message does not name a source that COROS accepts.
- A manual test confirmed the workaround: the "Device Changer" of fitfiletools.com with manufacturer Garmin and device Edge 530 gives a file for which COROS calculates the training load.
- This tool does the same change offline, so that no online tool gets the activity data.
- The tool does not upload the file. The user uploads the output file to COROS Training Hub manually.

## Context (from discovery)

- Files/components involved:
  - `1-before.fit`: the export from MyWhoosh (22032 bytes).
  - `1-after.fit`: the same activity after the fitfiletools.com "Device Changer" (28875 bytes).
  - The directory has no code and is not a git repository.
- Related patterns found (prior art):
  - [mywhoosh-to-garmin](https://github.com/marcelorodrigo/mywhoosh-to-garmin) (Python) changes the device data to a Garmin Edge. Its README gives product ID `3121` for the Edge 530.
  - [Fit File Faker](https://jat255.github.io/Fit-File-Faker) (Python) does the same change for Garmin Connect.
  - No COROS-specific source was found. The manual test with fitfiletools.com is the only evidence for COROS.
- Dependencies identified:
  - [`github.com/muktihari/fit`](https://github.com/muktihari/fit) v0.28.8 for decode and encode.
  - `github.com/tormoder/fit` was rejected, because its README says that the decoder discards the developer fields in records. This claim was not verified in the code.

### Result of the sample comparison

The comparison used `fitconv --verbose --raw --no-expand` of `github.com/muktihari/fit` v0.28.8 on the two sample files. Only the `Data` rows were compared.

| Item | `1-before.fit` | `1-after.fit` |
|---|---|---|
| Header size | 14 bytes | 14 bytes |
| Protocol version | 2.0 | 2.0 |
| Profile version | 21158 | 21205 |
| FIT sequences | 1 | 1 |
| Messages | 865 | 865 |
| `file_id` `manufacturer` | `331` | `1` (Garmin) |
| `file_id` `product` | `3570` | `3121` (Edge 530, shown as `garmin_product`) |
| `file_id` `serial_number` | `3313379353` | `3313379353` |
| `device_info` messages | 0 | 0 |
| `enhanced_speed`, `enhanced_altitude` in `record` | absent | added (848 each) |
| `enhanced_avg_speed`, `enhanced_max_speed` in `lap` and `session` | absent | added (6 and 5) |

- The message types are the same in the two files: 1 `file_id`, 1 `file_creator`, 1 `developer_data_id`, 5 `field_description`, 2 `event`, 848 `record`, 5 `lap`, 1 `session`, 1 `activity`.
- After removal of the added `enhanced_*` fields, the only different row is `file_id`.
- The added `enhanced_*` fields have the same values as `speed`, `altitude`, `avg_speed`, and `max_speed`. They come from the component expansion of the encoder of fitfiletools.com.
- The `session` message has developer fields (`UUID`, `Title`, `CurrentRouteId`, `IsEvent`). fitfiletools.com kept them.

## Development Approach

- **Testing approach**: TDD (tests first).
- Complete each task fully before the next task starts.
- Make small, focused changes.
- **CRITICAL: every task MUST include new/updated tests** for the code changes in that task.
  - Write the test first, see it fail, then write the code.
  - Tests cover success scenarios and error scenarios.
- **CRITICAL: all tests must pass before the next task starts.**
- **CRITICAL: update this plan file when the scope changes during implementation.**
- Run the tests after each change.

## Testing Strategy

- **Unit tests**: required for each task.
- **Synthetic input**: a test helper builds small FIT files in memory with the library encoder. As a result, the main tests do not need private activity data.
- **Sample input**: tests that use `testdata/1-before.fit` and `testdata/1-after.fit` call `t.Skip` when the files are absent.
- **Fidelity comparison rule** (applies to each test that compares an input with an output):
  - Decode the input bytes and the output bytes separately. Do not compare with the `*proto.FIT` value that the encoder got, because `Encoder.Encode` changes that value.
  - Decode the two sides with `decoder.WithNoComponentExpansion()`.
  - Decode the output with the checksum check on, so that the test proves a correct CRC.
  - Compare the protocol version, the profile version, the number of sequences, the message order, the fields with their values, and the developer fields.
- **E2E tests**: the project has no UI. One test builds the binary and runs it on a file, so that the shipped artifact is exercised.

## Progress Tracking

- Mark completed items with `[x]` immediately.
- Add newly found tasks with the ➕ prefix.
- Document blockers with the ⚠️ prefix.
- Keep the plan in sync with the work.

## Solution Overview

The tool does three steps: decode → change → encode.

1. **Decode** the input file with `decoder.New(r, decoder.WithNoComponentExpansion())` and the loop `for dec.Next() { dec.Decode() }`. Each `Decode` call returns a `*proto.FIT` that keeps unknown fields, unknown messages, and developer fields. Do not use `decoder.NewRaw`.
2. **Change** `manufacturer` and `product` in the `file_id` message.
3. **Encode** each sequence to the output file with `github.com/muktihari/fit/encoder`. The encoder writes the header, the message definitions, and the CRC.

Key design decisions:

- **Decode and encode, not an in-place byte patch.** A `file_id` message without a `product` field needs a new field, and an in-place patch cannot add one.
- **No component expansion.** The default decoder overwrites a stored field with the value that it calculates from a component. Example: a record with `speed=5000` and `enhanced_speed=5123` comes back with `enhanced_speed=5000`. `decoder.WithNoComponentExpansion()` prevents this.
- **Only `file_id` changes.** The sample files have no `device_info` message, and fitfiletools.com added none. Thus the tool does not touch `device_info`.
- **The tool does not add the `enhanced_*` fields.** fitfiletools.com added them, but they repeat values that the file already has. This is a hypothesis: COROS needs only the `file_id` change. The manual check in "Post-Completion" decides it.
  - ⚠️ The manual check disproved the hypothesis. For a second MyWhoosh export, COROS calculated no training load with the `file_id` change only, and it calculated the training load after the `enhanced_*` fields were added. PR [#1](https://github.com/mneverov/whooshtocoros/pull/1) (merge `a41924b`) adds the fields.
- **The device is fixed: Garmin Edge 530.** This is the only combination that the manual test confirmed. Flags for other devices are out of scope.
- **The serial number stays.** fitfiletools.com did not change it.
- **The input file is never changed.** The tool writes a new file and stops if the output path exists.

## Technical Details

- **Target values**: `manufacturer` = `typedef.ManufacturerGarmin` (`1`), `product` = `typedef.GarminProductEdge530` (`3121`).
- **`product` and `garmin_product`**: `garmin_product` is the name of a subfield of `product` (field number `2`) when the manufacturer is Garmin. It is the same field, not a second field.
- **`file_id` rules**:
  - If `file_id` has no `manufacturer` field or no `product` field, the tool adds the field.
  - All other fields of `file_id` stay (`type`, `serial_number`, `time_created`).
- **Chained FIT files** (one file with more than one FIT sequence):
  - The tool processes each sequence and changes each `file_id` that it finds.
  - If the first sequence has no `file_id`, the tool gives an error.
  - A later sequence without `file_id` is valid (for example a sequence that has only HR messages). The tool copies it unchanged.
- **Fidelity rule**: each message that is not `file_id` has the same fields, values, and developer fields as in the input. The protocol version and the profile version of the header stay. The byte layout of the file can be different.
- **Wrong CRC in the input**: the tool refuses the file with an error. This is the conservative default. There is no flag to ignore the CRC.
- ➕ **Data that the decoder cannot keep**: the decoder drops some data and writes only a log line, for example a developer field without `field_description`, or a field whose size does not agree with its base type. The tool passes `decoder.WithLogWriter` and refuses the file with an error that contains the log text. The sample logs nothing.
- **Protocol 1.0 header with developer fields**: the encoder refuses such a file with `protocol violation`. The tool reports this error and writes no output. The sample has protocol 2.0, so the tool does not raise the version.
- **CLI**:
  - `whooshtocoros <input.fit> [output.fit]`
  - Default output path: `<input base name>-edge530.fit` in the current directory. Example: `whooshtocoros ~/Downloads/ride.fit` writes `./ride-edge530.fit`.
  - If the output path exists, the tool gives an error and changes nothing. This also covers an output path that is the input path.
  - The tool opens the input first. Then it creates the output with `os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)`. `O_EXCL` refuses a path that exists in one atomic step. The file mode follows the umask. On an error after the creation, the tool closes and removes the output file, so that no partial output stays.
  - ⚠️ Changed after the review: the first version wrote a temporary file (`os.CreateTemp`) and renamed it. The check before the rename (`os.Lstat`) left a gap in which a new file at the output path could be overwritten. The output had mode `0600`, and the errors named the temporary file instead of the output path.
  - Exit code `0` on success, `1` on an error. Errors go to stderr.
- **Layout**: one `main` package in the repository root.

| File | Content |
|---|---|
| `main.go` | Argument parsing, file handling, exit codes. |
| `spoof.go` | `spoofDevice`, which changes `file_id`, and `convert`, which does decode → change → encode. |
| `spoof_test.go` | Unit tests with synthetic files and with the sample files. |
| `main_test.go` | CLI tests, which include the test of the built binary. |
| `testdata/` | `1-before.fit` and `1-after.fit`. |

## What Goes Where

- **Implementation Steps** (`[ ]` checkboxes): work in this repository.
- **Post-Completion** (no checkboxes): the upload to COROS and the check of the training load.

## Implementation Steps

### Task 1: Set up the module and the test data

This task adds no production code, so it has no unit tests.

**Files:**
- Create: `go.mod`
- Create: `go.sum`
- Move: `1-before.fit` → `testdata/1-before.fit`
- Move: `1-after.fit` → `testdata/1-after.fit`

- [x] run `go mod init github.com/mneverov/whooshtocoros`
- [x] add `github.com/muktihari/fit` at v0.28.8, or at a later release if one exists
- [x] move the two sample files to `testdata/`
- [x] check that `go build ./...` and `go vet ./...` run without an error
- ⚠️ With no `.go` file, `go vet ./...` exits with `no packages to vet`, and `go build ./...` fails until Task 4 adds `func main`. `go vet ./...` passed after Task 2, `go build ./...` after Task 4. No later release than v0.28.8 exists.

### Task 2: Prove that the round trip keeps all data

**Files:**
- Create: `spoof.go`
- Create: `spoof_test.go`

- [x] write a test helper that builds a synthetic FIT file with `FileHeader.ProtocolVersion: proto.V2` and these messages: `file_id`, a `record` with an unknown field, a `record` with `speed` and `enhanced_speed` set to different values, a message with an unknown global message number, and a `session` with a developer field
- [x] write a compare helper that implements the fidelity comparison rule from "Testing Strategy"
- [x] write a failing test: `convert` gives an output in which each message that is not `file_id` is the same as in the synthetic input; this includes the different `speed` and `enhanced_speed` values
- [x] write the same test for `testdata/1-before.fit`, with `t.Skip` when the file is absent
- [x] write a failing test: a file with two chained sequences keeps the two sequences
- [x] write a failing test: the output passes a decode with the checksum check on
- [x] implement the decode → encode part of `convert` in `spoof.go` with `decoder.WithNoComponentExpansion()`
- [x] write tests for the error cases: input that is not a FIT file, input with a wrong CRC, and a protocol 1.0 header with developer fields
- ➕ added an error case for an empty input (`io.EOF`), and a check that the unknown field, the unknown message, and the developer field are in the output. Without this check, the comparison can pass when the decoder drops them on the two sides.
- [x] run `go test ./...` - must pass before Task 3

### Task 3: Change the device fields in `file_id`

**Files:**
- Modify: `spoof.go`
- Modify: `spoof_test.go`

- [x] write a failing test: after `convert`, `file_id` has `manufacturer` `1` and `product` `3121`, and its other fields stay
- [x] write a failing test: a `file_id` without a `manufacturer` field and without a `product` field gets the two fields
- [x] write a failing test: a file whose first sequence has no `file_id` gives an error
- [x] write a failing test: in a chained file with a `file_id` in each sequence, each `file_id` gets the change
- [x] write a failing test: a chained file whose second sequence has no `file_id` gives no error, and the second sequence stays the same
- [x] implement `spoofDevice` in `spoof.go` and call it from `convert`
- [x] write a reference test with `t.Skip` when the files are absent: the `file_id` of the output for `testdata/1-before.fit` is the same as the `file_id` of `testdata/1-after.fit`, and all other messages are the same as in `testdata/1-before.fit`
- [x] run `go test ./...` - must pass before Task 4

### Task 4: Add the CLI

**Files:**
- Create: `main.go`
- Create: `main_test.go`

- [x] write failing tests for the argument handling: no argument and more than two arguments give a usage message and exit code `1`
- [x] write a failing test: one argument with an input in a different directory gives the output `<input base name>-edge530.fit` in the current directory
- [x] write failing tests for the error cases: the input does not exist, the output path exists, the output path is the input path
- [x] write a failing test: an error during the conversion leaves no output file and no temporary file
- ➕ after the review: tests for an output directory that does not exist (the error names the output path) and for the output file mode (the same as a file from `os.Create`)
- [x] implement `main.go` with a `run(args []string, stderr io.Writer) int` function that the tests call, with `os.OpenFile` and `O_EXCL` on the output path (⚠️ the first version used a temporary file and a rename, see "Technical Details")
- [x] write a test that builds the binary with `go build`, runs it on a synthetic file, and decodes the output
- ➕ added a success test with an explicit output path (`TestRunExplicitOutput`). The error tests also check that the files in the directory stay unchanged.
- [x] run `go test ./...` - must pass before Task 5

- ➕ Review fixes in `spoof.go` and `spoof_test.go`:
  - the tool refuses a file for which the decoder writes a log line (`decoder.WithLogWriter`), with a test for a developer field without `field_description`
  - a byte-level test for the sample: same length, exactly 6 different bytes (4 contiguous bytes for `manufacturer` and `product`, and the 2 bytes of the file CRC)
  - tests for two `file_id` messages in one sequence, and for a `file_id` without only `manufacturer` or only `product`
  - removed `TestConvertOutputPassesChecksum` (each `decodeFIT` call checks the CRC) and `TestConvertKeepsChainedSequences` (the same input and checks as a subtest of `TestConvertSetsDeviceInChainedSequences`)

### Task 5: Verify acceptance criteria

- [x] run the full test suite: `go test -count=1 ./...`
- [x] run `go vet ./...`
- [x] run the built binary on `testdata/1-before.fit`, convert the output with `fitconv --verbose --raw --no-expand`, and check that the only different `Data` row is `file_id`
- ➕ Result: the only different `Data` row is `file_id` (`manufacturer` `331` → `1`, `product` `3570` → `garmin_product` `3121`). The `Definition` rows and the 14 header bytes are identical. The output has the same size as the input (22032 bytes), and 6 bytes differ.

### Task 6: [Final] Update documentation

- [x] write `README.md`: purpose, installation with `go install`, usage, the default output path, the fixed device, and the statement that the output file misstates its origin
- [x] move this plan to `docs/plans/completed/`

## Post-Completion

*These items need manual work or external systems.*

**Manual verification:**
- Upload the output file of the tool to COROS Training Hub.
- Check that COROS shows the training load for the activity.
- If COROS shows no training load, the hypothesis about the `enhanced_*` fields is wrong. Then add a task that adds `enhanced_speed`, `enhanced_altitude`, `enhanced_avg_speed`, and `enhanced_max_speed` as fitfiletools.com does.
- ⚠️ Result: COROS showed no training load for the output of this plan. PR [#1](https://github.com/mneverov/whooshtocoros/pull/1) adds the `enhanced_*` fields. With them, COROS shows the training load.

**Open decisions:**
- Git: the directory is not a git repository. The user decides if and when `git init` runs.
- Public repository: the sample files contain private activity data (heart rate, serial number). If the repository becomes public, add `testdata/*.fit` to `.gitignore`. The tests that use the sample files then skip.
