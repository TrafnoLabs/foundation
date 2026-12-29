package kbservice

import (
	"github.com/SgtFlame/foundation/backend/features/authz"
	"github.com/SgtFlame/foundation/backend/features/extensions"
)

// ContributeAccess declares the knowledge base's resource types: the
// folders outside Volumes ("tenant:1/kb") and each Volume
// ("tenant:1/volume:<id>"), whose grants also cover its files.
func ContributeAccess(reg *extensions.Registry) {
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "kb", Source: "kb", Order: 90}, Title: "Knowledge base", Parent: "tenant",
		Actions: []authz.Action{
			{Name: "read", Title: "Browse the folders", Class: authz.ClassRead},
			{Name: "write", Title: "Make folders and Libraries", Class: authz.ClassWrite},
		},
	})
	authz.ResourceTypes.Register(reg, authz.ResourceType{
		Descriptor: extensions.Descriptor{ID: "volume", Source: "kb", Order: 91}, Title: "Libraries", Parent: "tenant",
		Actions: []authz.Action{
			{Name: "read", Title: "Open the Library and its files", Class: authz.ClassRead, AsMaker: true},
			{Name: "write", Title: "Edit its files and make folders and files", Class: authz.ClassWrite},
			{Name: "classify", Title: "Set how sensitive its files are, which decides the models that may read them", Class: authz.ClassAdmin},
			{Name: "deploy", Title: "Deploy managed Libraries, such as the Axiom Documentation, that nobody else may change", Class: authz.ClassAdmin, On: authz.OnApp},
		},
	})
}
