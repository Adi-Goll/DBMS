// Package proptest holds DBMS's property-based tests.
//
// They live outside the library's own module so that rapid, the generator library they need,
// stays out of the dependency graph every consumer of DBMS inherits. See go.mod for why a
// test-only requirement is not free.
//
// Everything here drives DBMS through its public API. BTree has no exported constructor yet,
// so a model test of the tree against a map cannot be written from here; the properties cover
// the error contract and Insert's validation, stated over inputs of any shape rather than the
// few cases the root module's table tests spell out.
package proptest
