package mpv

// mpvProc abstracts an in-process libmpv instance so Controller can share its
// IPC, state, and exit handling with the subprocess backend on Windows.
type mpvProc interface {
	pid() uint32
	wait()
	stop()
}
