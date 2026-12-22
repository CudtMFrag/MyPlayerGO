package winx

// NvidiaVfgHW is what NVIDIA Video Frame Generation finds on this computer:
// whether it can run, and the NVIDIA driver's version ("" without one).
type NvidiaVfgHW struct {
	Supported bool
	Driver    string
}
