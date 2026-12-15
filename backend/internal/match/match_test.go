package match

import "testing"

func TestComputeCoverage(t *testing.T) {
	cv := "Ingénieur DevOps. Compétences : Kubernetes, Terraform, Python, anglais courant. 6 years of Python."
	r := Compute(cv, []string{"Kubernetes", "AWS"}, []string{"Terraform", "Go"}, nil, nil)
	if len(r.MustFound) != 1 || r.MustFound[0] != "Kubernetes" || len(r.MustMissing) != 1 {
		t.Errorf("must: %+v", r)
	}
	// (2*1 + 1) / (2*2 + 2) = 50%
	if r.KeywordScore != 50 || r.Score != 50 {
		t.Errorf("score = %d / %d", r.KeywordScore, r.Score)
	}
	ai := 90
	if r := Compute(cv, []string{"Kubernetes", "AWS"}, []string{"Terraform", "Go"}, nil, &ai); r.Score != 70 {
		t.Errorf("blend = %d", r.Score)
	}
}

func TestContainsWholeWordsAndAccents(t *testing.T) {
	cv := " " + Normalize("Compétences: C++, Go, Golang; 5 ans d'expérience Python") + " "
	cases := map[string]bool{"competences": true, "C++": true, "Go": true, "Java": false, "Py": false,
		"5+ years of Python experience": true, "5+ years of Rust experience": false, "Python": true}
	for req, want := range cases {
		if got := Contains(cv, req); got != want {
			t.Errorf("Contains(%q) = %v, want %v", req, got, want)
		}
	}
}
