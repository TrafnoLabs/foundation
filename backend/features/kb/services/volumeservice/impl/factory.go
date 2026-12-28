package impl

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/SgtFlame/foundation/backend/features/config"
	"github.com/SgtFlame/foundation/backend/features/kb/pages"
	"github.com/SgtFlame/foundation/backend/features/kb/services/volumeservice"
)

// Option configures the service created by CreateService.
type Option func(*service)

// WithRoot sets the absolute directory that volume paths are resolved against.
func WithRoot(root string) Option {
	return func(s *service) {
		s.root = root
	}
}

// WithFileEvents sets the bus that created files are announced on.
func WithFileEvents(events volumeservice.FileEvents) Option {
	return func(s *service) {
		s.events = events
	}
}

// WithUploads sets where the pieces of added files wait and how the settings
// are read, both asked for when they are needed since they are made later than
// the service (forge 84b-2).
func WithUploads(uploads func() volumeservice.Uploads, settings func() config.Reader) Option {
	return func(s *service) {
		s.getUploads, s.getSettings = uploads, settings
	}
}

// Late gives the service what WithUploads does, for a server that wires it
// from the feature's own file: also after the service was made.
func Late(uploads func() volumeservice.Uploads, settings func() config.Reader) {
	lateMu.Lock()
	defer lateMu.Unlock()
	lateUploads, lateSettings = uploads, settings
}

var (
	lateMu       sync.RWMutex
	lateUploads  func() volumeservice.Uploads
	lateSettings func() config.Reader
	lateViewer   *pages.Viewer
	lateScanner  volumeservice.Scanner
)

// WithScanner sets what has scanned pages read by a model (forge 84c-2).
func WithScanner(sc volumeservice.Scanner) Option {
	return func(s *service) { s.scanner = sc }
}

// LateScanner gives the service what WithScanner does, as Late does its own.
func LateScanner(sc volumeservice.Scanner) {
	lateMu.Lock()
	defer lateMu.Unlock()
	lateScanner = sc
}

func (s *service) scans() volumeservice.Scanner {
	if s.scanner != nil {
		return s.scanner
	}
	lateMu.RLock()
	defer lateMu.RUnlock()
	return lateScanner
}

// WithViewer sets what shows the pages of PDFs (forge 84c-1).
func WithViewer(v *pages.Viewer) Option {
	return func(s *service) { s.viewer = v }
}

// LateViewer gives the service what WithViewer does, as Late does its own.
func LateViewer(v *pages.Viewer) {
	lateMu.Lock()
	defer lateMu.Unlock()
	lateViewer = v
}

func (s *service) pages() *pages.Viewer {
	if s.viewer != nil {
		return s.viewer
	}
	lateMu.RLock()
	defer lateMu.RUnlock()
	return lateViewer
}

func (s *service) uploads() volumeservice.Uploads {
	get := s.getUploads
	if get == nil {
		lateMu.RLock()
		get = lateUploads
		lateMu.RUnlock()
	}
	if get == nil {
		return nil
	}
	return get()
}

func (s *service) settings() config.Reader {
	get := s.getSettings
	if get == nil {
		lateMu.RLock()
		get = lateSettings
		lateMu.RUnlock()
	}
	if get == nil {
		return nil
	}
	return get()
}

var (
	instance *service
	once     sync.Once
)

// CreateService returns the singleton volumeservice.Service. Options are only
// applied by the first call; later calls return the existing instance.
func CreateService(opts ...Option) volumeservice.Service {
	once.Do(func() {
		instance = &service{root: defaultRoot()}
		for _, opt := range opts {
			opt(instance)
		}
	})
	return instance
}

// defaultRoot is ~/.foundation/kb, or the same under the temp directory when
// there is no home directory.
func defaultRoot() string {
	base, err := os.UserHomeDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, ".foundation", "kb")
}

// New makes a service that is not the singleton, for tests that need one
// per knowledge base root (forge 35a-2).
func New(opts ...Option) volumeservice.Service {
	s := &service{root: defaultRoot()}
	for _, opt := range opts {
		opt(s)
	}
	return s
}
