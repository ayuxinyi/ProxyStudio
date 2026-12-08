//! Side-effect-free rules for the future desktop backend. FFI belongs in the
//! temporary migration bridges, not in this reusable library.

#![forbid(unsafe_code)]

pub mod endpoint;
pub mod snapshot;
pub mod terminal;
