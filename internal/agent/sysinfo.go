package agent

import (
	"golang.org/x/sys/windows/registry"
)

func osVersion() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return "Windows"
	}
	defer k.Close()
	name, _, _ := k.GetStringValue("ProductName")
	disp, _, _ := k.GetStringValue("DisplayVersion")
	build, _, _ := k.GetStringValue("CurrentBuild")
	// Windows 11, kayıt defterinde hâlâ "Windows 10" yazar; derleme numarasından ayırt edilir.
	if len(build) >= 5 && build >= "22000" && len(name) > 10 && name[:10] == "Windows 10" {
		name = "Windows 11" + name[10:]
	}
	if disp != "" {
		name += " " + disp
	}
	return name
}
