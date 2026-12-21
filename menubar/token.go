package main

import "strings"

const openAI = "https://api.openai.com/v1"

func tokenMenu(now state, person orders) entry {
	item := entry{title: "API Tokens"}
	if now.OpenAIToken == keyEnvironment {
		return entry{title: "API Tokens: From TOOLAZY_API_KEY", disabled: true}
	}
	add := func(name, address, source string) {
		if source == keySaved {
			item.sub = append(item.sub, entry{title: name + " · Saved", disabled: true},
				entry{title: "Replace " + name + " Token…", choose: func() { person.editToken(address, false) }},
				entry{title: "Remove " + name + " Token…", choose: func() { person.editToken(address, true) }})
		} else {
			item.sub = append(item.sub, entry{title: "Add " + name + " Token…", choose: func() { person.editToken(address, false) }})
		}
	}
	add("OpenAI", openAI, now.OpenAIToken)
	if s := now.Settings; s.Provider == "openai" && strings.TrimSuffix(s.BaseURL, "/") != openAI {
		add(serverName(s.Provider, s.BaseURL), s.BaseURL, now.ServerToken)
	}
	item.sub = append(item.sub, entry{title: "Add or Replace Other Server Token…", choose: func() { person.editToken("", false) }},
		entry{title: "Remove Other Server Token…", choose: func() { person.editToken("", true) }})
	return item
}

func (a *app) editToken(address string, remove bool) {
	if address == "" {
		address = askFor("Which OpenAI-compatible server?", "Enter the base URL only. Use HTTPS or a local loopback address.", nil, "", "Continue")
		if address == "" {
			return
		}
	}
	value := ""
	if remove {
		if !confirm("Remove saved API token?", address+"\nThis removes the Keychain entry and leaves the token valid with the provider.", "Remove") {
			return
		}
	} else {
		value = askForSecret("API token for "+address, "Type or paste the token. TooLazy saves it in macOS Keychain for this server address.", "Save")
		if value == "" {
			return
		}
	}
	if _, err := ask(a.shown.now.socket, request{Token: &TokenChange{BaseURL: address, Value: &value}}, slow); err != nil {
		tell("Could not update API token", err.Error())
		return
	}
	a.listed = listing{}
	a.shown.models = nil
}
