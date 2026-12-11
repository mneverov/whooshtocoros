# whooshtocoros

`whooshtocoros` copies a MyWhoosh `.fit` file and names a Garmin Edge 530 as the recording device in the copy.

## Why

COROS Training Hub imports a MyWhoosh activity, but it does not calculate the training load for it. In a manual test, COROS calculated the training load after the "Device Changer" of fitfiletools.com set the device to a Garmin Edge 530. This tool makes the same device change offline, so that no online tool gets the activity data.

## Install

Go 1.27 or later is necessary.

```sh
git clone https://github.com/mneverov/whooshtocoros
cd whooshtocoros
go install .
```

## Use

```sh
whooshtocoros <input.fit> [output.fit]
```

- With one argument, the tool writes `<input base name>-edge530.fit` into the current directory. Example: `whooshtocoros ~/Downloads/ride.fit` writes `./ride-edge530.fit`.
- With two arguments, the tool writes the output to the second path.
- The tool never changes the input file, and it never overwrites a file. If the output path exists, the tool gives an error.
- The exit code is `0` on success and `1` on an error.

Then upload the output file to COROS Training Hub manually. If COROS already has the original activity, delete it first.

## What the tool changes

The tool changes two fields of the `file_id` message:

| Field | MyWhoosh value | New value |
|---|---|---|
| `manufacturer` | `331` | `1` (Garmin) |
| `product` | `3570` | `3121` (Edge 530) |

The tool also adds the `enhanced_*` fields, as the "Device Changer" of fitfiletools.com does. COROS calculated no training load for a file with only the `file_id` change. It calculated the training load for the same activity after the `enhanced_*` fields were added.

The FIT profile defines each `enhanced_*` field as a component of a shorter field. The tool adds such a field only when the message does not have it, and only when the source field has a valid value. The physical value stays the same. Examples:

| Message | Source field | Added field |
|---|---|---|
| `record` | `speed`, `altitude` | `enhanced_speed`, `enhanced_altitude` |
| `lap`, `session` | `avg_speed`, `max_speed`, `avg_altitude`, `min_altitude`, `max_altitude` | `enhanced_avg_speed`, `enhanced_max_speed`, `enhanced_avg_altitude`, `enhanced_min_altitude`, `enhanced_max_altitude` |

All other data stays: records, laps, session, developer fields, unknown fields, the serial number, and the header versions. For the sample export in `testdata/`, the output has the same messages and field values as the fitfiletools.com output. Only the field order and the profile version in the header are different.

The device is fixed. There is no flag to select a different device.

**The output file misstates its origin.** It says that a Garmin Edge 530 recorded the activity. Use it only for your own activities.

## Limits

The tool decodes the file and encodes it again with [`github.com/muktihari/fit`](https://github.com/muktihari/fit). It refuses a file when it cannot keep all data:

- a file with a wrong CRC
- a file whose first FIT sequence has no `file_id` message
- a file with a developer field that has no `field_description`, or with a field whose size does not agree with its type
- a file with a protocol 1.0 header that contains developer fields

Two cases are known in which data can change without an error. They did not occur in the tested MyWhoosh export:

- The library removes invalid UTF-8 bytes from a string field, for example from a title that was cut in the middle of a character.
- The library scales a `float64` developer field again when its `field_description` has a scale or an offset. MyWhoosh does not write such fields.

## Test

```sh
go test ./...
```

The tests that use the sample files in `testdata/` skip when the files are absent.
