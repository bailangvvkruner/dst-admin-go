package game

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// isDstNullRendererProcess also matches the _1 real binary used by LD_PRELOAD
// launchers (LuaJIT wrappers rename the stock executable and exec it).
func isDstNullRendererProcess(name string) bool {
	return strings.HasPrefix(name, "dontstarve_dedicated_server_nullrenderer")
}

// LinuxWorldProcesses matches complete argv values rather than fixed ps columns.
func LinuxWorldProcesses(cluster string) (map[string]DstPsAux, error) {
	output, err := exec.Command("ps", "-eo", "pid=,pcpu=,pmem=,vsz=,rss=").Output()
	if err != nil {
		return nil, err
	}
	result := map[string]DstPsAux{}
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 5 {
			continue
		}
		if _, err := strconv.ParseUint(fields[0], 10, 32); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", fields[0], "cmdline"))
		if err != nil {
			continue // A process may exit between the snapshot and this read.
		}
		args := strings.Split(strings.TrimRight(string(data), "\x00"), "\x00")
		if len(args) == 0 || !isDstNullRendererProcess(filepath.Base(args[0])) {
			continue
		}
		var processCluster, shard string
		for i := 1; i+1 < len(args); i++ {
			switch args[i] {
			case "-cluster":
				processCluster = args[i+1]
				i++
			case "-shard":
				shard = args[i+1]
				i++
			}
		}
		if processCluster != cluster || shard == "" {
			continue
		}
		result[shard] = DstPsAux{CpuUage: fields[1], MemUage: fields[2], VSZ: fields[3], RSS: fields[4]}
	}
	return result, nil
}
