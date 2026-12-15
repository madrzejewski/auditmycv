package skills

import (
	"testing"
)

func names(hits []Hit) map[string]int {
	m := map[string]int{}
	for _, h := range hits {
		m[h.Name] = h.Count
	}
	return m
}

func TestCatalogParses(t *testing.T) {
	c := Default()
	if len(c.Keywords) < 400 {
		t.Fatalf("catalogue too small: %d", len(c.Keywords))
	}
}

func TestFind(t *testing.T) {
	text := `Ingénieure DevOps — Node.js, C#, C++ et .NET ; CI/CD avec GitLab CI.
Python, PHP 8, Apache Kafka, Kubernetes (k8s), Docker. Gestion de projet, travail en équipe.
J'ai travaillé en R&D. Anglais C1. Permis B. Go et golang. go to the moon.`
	got := names(Default().Find(text))
	for _, want := range []string{"Node.js", "C#", "C++", ".NET", "CI/CD", "GitLab CI", "Python", "PHP", "Kafka",
		"Kubernetes", "Docker", "Gestion de projet", "Travail en équipe", "Anglais", "Permis B", "Go", "DevOps"} {
		if got[want] == 0 {
			t.Errorf("%s not found in %v", want, got)
		}
	}
	if got["Kubernetes"] != 2 || got["Go"] != 2 {
		t.Errorf("counts: Kubernetes %d, Go %d", got["Kubernetes"], got["Go"])
	}
	// "j'ai" is not AI, "R&D" is not R, "Apache Kafka" is not the Apache web server, "C1" is not C.
	for _, wrong := range []string{"Intelligence artificielle", "R", "Apache HTTP Server", "C"} {
		if got[wrong] != 0 {
			t.Errorf("false positive %s", wrong)
		}
	}
}

func TestClassify(t *testing.T) {
	c := Default()
	tech := c.Find("Python Django PostgreSQL Docker Kubernetes Terraform AWS Linux Git")
	if f := c.Classify(tech, "Ingénieur DevOps"); f[0].Family != "tech" {
		t.Errorf("tech CV classified as %v", f)
	}
	finance := c.Find("Comptabilité générale, fiscalité, consolidation IFRS, trésorerie, SAP FI, Excel, contrôle de gestion")
	if f := c.Classify(finance, "Contrôleuse de gestion"); f[0].Family != "finance" {
		t.Errorf("finance CV classified as %v", f)
	}
	if f := c.Classify(c.Find("Anglais, Excel, travail en équipe"), ""); f[0].Family != "other" {
		t.Errorf("generic CV classified as %v", f)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"Node.js": "node-js", "C#": "c-sharp", "C++": "c-plus-plus", ".NET": "dotnet",
		"Gros œuvre": "gros-oeuvre", "Management d'équipe": "management-d-equipe"} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}
