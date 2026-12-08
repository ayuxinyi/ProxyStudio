module proxystudio/rust/toolconfigshadow

go 1.26.0

require (
	proxystudio v0.0.0
	rust-anything.local/toolconfig_bridge v0.0.0
)

replace proxystudio => ../../../..

replace rust-anything.local/toolconfig_bridge => ..
