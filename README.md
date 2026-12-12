# batchbench

Compare local read-and-hash speed across worker counts. Each worker streams one file at a time through SHA-256. The CLI uses only the Go standard library (Go 1.22+).

```sh
go test ./...
go run . -h
```

The default is `1,2,4,8`. Use positive integers. Each of five rounds runs every listed setting once, in a shuffled order generated with a fixed seed of 42. The table keeps your original order. A repeated count gets its own five samples.

## Reproducible example

From the project directory, generate 16 files of each size using Python 3 and a POSIX shell. This needs 144 MiB of space. Start with no existing `demo` directory. To repeat the benchmark, reuse the files.

```sh
python3 - <<'PY'
from pathlib import Path

for mib in (1, 8):
    folder = Path("demo") / f"{mib}MiB"
    folder.mkdir(parents=True)
    for i in range(16):
        block = bytes((i + j) % 256 for j in range(256)) * 4096
        with (folder / f"{i:02}.bin").open("xb") as f:
            for _ in range(mib):
                f.write(block)
PY
go run . -workers 1,2,4,8 demo/1MiB
go run . -workers 1,2,4,8 demo/8MiB
```

## Reading the table

- WORKERS is requested concurrency. ACTIVE is the pool size, capped at the file count. A single file is never split across workers.
- FILES and BYTES describe the entire input per pass. MEDIAN ELAPSED is the middle of the five sorted durations. Each duration includes worker setup, opening, reading, hashing and closing files. MiB/s is total bytes divided by 1,048,576 and the median time in seconds.
- The CLI lists regular files recursively once, skipping symlinks. It excludes discovery and cross-pass verification from timing. Empty folders, read errors and mismatched results fail the run. Empty files are valid.
- Use a trusted, unchanged folder. New files after discovery are ignored. Memory includes one 128 KiB buffer per active worker plus paths and checksums per file. Keep worker counts within local memory and open-file limits.

These are local read-and-hash results. Freshly written files may already be cached, and later passes may benefit from earlier reads. Shuffling does not clear the filesystem cache. Repeat runs in different orders and compare similar conditions. CPU, storage and background activity can change the result. This benchmark does not predict production throughput.

## License

MIT. See [LICENSE](LICENSE).
