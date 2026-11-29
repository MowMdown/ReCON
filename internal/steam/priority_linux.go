package steam

import "syscall"

// lowerThreadPriority gives the calling OS thread the lowest CPU priority
// (nice 19). The caller has locked its goroutine to the thread. Needs no
// privileges; a failure only means the search runs at normal priority.
func lowerThreadPriority() {
	_ = syscall.Setpriority(syscall.PRIO_PROCESS, syscall.Gettid(), 19)
}
