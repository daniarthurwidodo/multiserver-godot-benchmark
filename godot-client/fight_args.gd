class_name FightArgs
# Reads an option. A web build reads the URL query (?host=...). A native build reads --name=value after `--`.

const WEB_FEATURE := "web"
const QUERY_SCRIPT := "new URLSearchParams(window.location.search).get('%s')"


static func read(option_name: String, default_value: String) -> String:
	if OS.has_feature(WEB_FEATURE):
		var value = JavaScriptBridge.eval(QUERY_SCRIPT % option_name)
		return default_value if value == null or str(value).is_empty() else str(value)
	var prefix := "--%s=" % option_name
	for argument in OS.get_cmdline_user_args():
		if argument.begins_with(prefix):
			return argument.trim_prefix(prefix)
	return default_value
