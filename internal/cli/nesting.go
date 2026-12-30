package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eggoor/eMuster/internal/paths"
)

// maxLevel is how deep jobs can be nested. A job at level 1 is started by the
// user or the agent the user talks to, a job at level 2 by the agent CLI that
// does a level 1 job. Jobs at level 2 go to API providers only, whose models
// cannot run commands, so nothing starts a third level.
const maxLevel = 2

// jobEnvName is the variable that tells the programs of an agent job which job
// they belong to.
const jobEnvName = "EMUSTER_JOB"

// jobEnv returns the variables an agent CLI gets for a job. The directories make
// an emuster that the agent runs use the same catalog and jobs as this one, also
// when they were given as flags.
func jobEnv(dirs paths.Dirs, jobID string) []string {
	env := []string{jobEnvName + "=" + jobID}
	for _, v := range []struct{ name, dir string }{
		{"EMUSTER_HOST_CONFIG_DIR", dirs.HostConfig},
		{"EMUSTER_CONFIG_DIR", dirs.UserConfig},
		{"EMUSTER_STATE_DIR", dirs.State},
	} {
		if abs, err := filepath.Abs(v.dir); v.dir != "" && err == nil {
			env = append(env, v.name+"="+abs)
		}
	}
	return env
}

// parentJob returns the job from inside which eMuster runs, if any: the one that
// EMUSTER_JOB names or, for agent CLIs that do not pass their environment on, the
// running job whose folder holds one of the places. A finished job does not count
// there, because its result is reviewed in its folder.
//
// This keeps agents to the rules by mistake or misunderstanding; it cannot stop
// one that sets out to get around them.
func parentJob(dirs paths.Dirs, now time.Time, places ...string) (jobMeta, bool) {
	if id := os.Getenv(jobEnvName); id != "" && id == filepath.Base(id) {
		if meta, err := loadJobMeta(ensureJobDir(dirs.State, id)); err == nil {
			return meta, true
		}
	}
	jobs := realPath(filepath.Join(dirs.State, "jobs"))
	for _, place := range places {
		if place == "" {
			continue
		}
		rel, err := filepath.Rel(jobs, realPath(place))
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		id, _, _ := strings.Cut(filepath.ToSlash(rel), "/")
		jobDir := ensureJobDir(dirs.State, id)
		meta, err := loadJobMeta(jobDir)
		if err != nil || meta.Status != "running" {
			continue
		}
		if created, ok := jobCreatedTime(jobDir, meta, nil); ok && now.Sub(created) < 24*time.Hour {
			return meta, true
		}
	}
	return jobMeta{}, false
}

// realPath makes a path absolute and resolves links where it can.
func realPath(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return path
}

// level returns how deep the job is nested. Jobs of older versions have no level.
func (m jobMeta) level() int {
	return max(m.Level, 1)
}

// refuseInJob reports whether eMuster runs inside a job, and then says that the
// command is not available there: it would start agent CLIs and paid providers
// past the limits of the job.
func refuseInJob(dirs paths.Dirs, d deps, command string, stderr io.Writer) bool {
	cwd, _ := os.Getwd()
	parent, ok := parentJob(dirs, d.now(), cwd)
	if ok {
		fmt.Fprintf(stderr, "%s is not available inside a job (%s)\n", command, parent.ID)
	}
	return ok
}
