package main

import "golang.org/x/sys/windows/registry"

func savedToken(name string) string {
	for _, src := range []struct {
		root registry.Key
		key  string
	}{
		{registry.CURRENT_USER, `Environment`},
		{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`},
	} {
		k, err := registry.OpenKey(src.root, src.key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		value, _, err := k.GetStringValue(name)
		k.Close()
		if err == nil && value != "" {
			return value
		}
	}
	return ""
}
