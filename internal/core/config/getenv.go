package config

// envAliases maps variable names that the copied bellud loaders read to the
// mapped variable that holds the same config key. The loaders in
// internal/config use BELLU_<KEY> names derived from dotted keys, which differ
// from the names of the clean config for the scanner path.
var envAliases = map[string]string{
	"BELLU_SCANNERS_BELLUSCAN_PATH": "BELLU_BELLU_SCAN_PATH",
}

// LookupEnv is Getenv in the (value, ok) form used by config.LoadBelluScan,
// config.LoadSeek, config.LoadCVE and seek/bskg.Load. ok is false for an empty
// value.
func (r *Resolved) LookupEnv(name string) (string, bool) {
	if a, ok := envAliases[name]; ok {
		if v := r.lookup(a); v != "" {
			return v, true
		}
	}
	v := r.Getenv(name)
	return v, v != ""
}

// Getenv returns a func(string) string view for config.Load and
// facade.LoadConfig. It reads the snapshot on every call, so a swapped
// snapshot is seen by loaders called later.
func (s *Snapshot) Getenv() func(string) string {
	return func(name string) string {
		v, _ := s.Current().LookupEnv(name)
		return v
	}
}

// LookupEnv returns the (value, ok) view for the loaders that take one.
func (s *Snapshot) LookupEnv() func(string) (string, bool) {
	return func(name string) (string, bool) { return s.Current().LookupEnv(name) }
}
