# Synthetic Universe Go module

The [portable contract](../contracts/synthetic-universe/README.md) specifies
the algorithm and the independently calculated exact vectors. Construct an
immutable Universe with `New` and call `At` with an ordinal. A Universe owns
the versioned compatible vocabulary and requires no fabric, Repository or
node dependencies. The package is safe for concurrent identity lookup.
