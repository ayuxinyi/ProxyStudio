module proxystudio/rust/endpointshadow

go 1.26.0

require (
	proxystudio v0.0.0
	rust-anything.local/endpoint_core v0.0.0
)

replace proxystudio => ../../../..

replace rust-anything.local/endpoint_core => ..
