# Contributing

Bug reports, sample files and pull requests are welcome. For a new format or a
change to the public API, please open an issue first so we can agree on it.

## Making a change

1. Fork the repository and create a branch.
2. Write a test that fails, then make it pass.
3. Run the checks:

   ```
   gofmt -l .
   go vet ./...
   go test ./...
   ```

4. Open a pull request against `main`. One change per pull request, please.

Nobody pushes to `main` directly. Every change goes through a pull request that
passes CI and that a maintainer has reviewed. Pull requests are squashed into
one commit.

## Guidelines

- **No dependencies.** The library uses only the standard library.
- **Treat every file as hostile.** Read through `source` or `cursor`, which check
  bounds. Never allocate from a size in the file without checking it, and make
  sure every loop moves forward. For parser changes, also run
  `go test -run '^$' -fuzz=FuzzAnalyze -fuzztime=2m .`
- **Be lenient.** If something can be skipped, add a warning and carry on.
- **Keep samples small.** Add them to `testdata/generate.sh` where possible, or
  build the bytes in the test. Do not submit copyrighted media.

## Licence

Contributions are under the [Mozilla Public License 2.0](LICENSE). Code taken
from getID3 must keep the note at the top of the file saying where it came from.
