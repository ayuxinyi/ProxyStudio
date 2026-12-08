//! macOS application service. Default Go/Wails and the Tauri read-only entry
//! remain available; mutation is an explicit, separately authorized startup mode.
#![forbid(unsafe_code)]

pub mod model;
pub mod repository;
mod service;
mod system;

pub use service::Service;
pub use system::{NativeSystem, SystemConfiguration};

#[cfg(any(test, feature = "test-support"))]
pub mod test_support;
