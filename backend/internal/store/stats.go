package store

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"

	"atscan/internal/skills"
)

// Anonymous keyword statistics. The counters are the only thing recorded: no
// scan id, no user, no text. A CV is counted once (its first finished
// analysis), under its job family; a job ad is counted each time a new one
// is pasted.

// StoredSkill is a keyword found in a document, as kept on the scan.
type StoredSkill struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

func toStored(hits []skills.Hit) []StoredSkill {
	out := make([]StoredSkill, 0, len(hits))
	for _, h := range hits {
		out = append(out, StoredSkill{ID: h.ID, Name: h.Name, Kind: h.Kind, Count: h.Count})
	}
	return out
}

// SyncKeywords upserts the catalogue (start-up), so statistics can reference
// it; entries removed from the catalogue go, with their counters.
func (s *Store) SyncKeywords(ctx context.Context, kws []*skills.Keyword) error {
	batch := &pgx.Batch{}
	ids := make([]string, len(kws))
	for i, k := range kws {
		ids[i] = k.ID
	}
	batch.Queue(`DELETE FROM keywords WHERE id <> ALL($1)`, ids)
	for _, k := range kws {
		fams := k.Families
		if fams == nil {
			fams = []string{}
		}
		batch.Queue(`INSERT INTO keywords (id, name, kind, families, aliases) VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (id) DO UPDATE SET name = $2, kind = $3, families = $4, aliases = $5, updated_at = now()
			WHERE (keywords.name, keywords.kind, keywords.families, keywords.aliases) IS DISTINCT FROM ($2, $3, $4, $5)`,
			k.ID, k.Name, k.Kind, fams, k.Aliases)
	}
	return s.Pool.SendBatch(ctx, batch).Close()
}

// addStats adds (sign = 1) or removes (sign = -1) one document and its keywords.
func addStats(ctx context.Context, tx pgx.Tx, source, family string, items []StoredSkill, sign int) error {
	if family == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO document_stats (source, family, docs) VALUES ($1, $2, greatest($3, 0))
		ON CONFLICT (source, family) DO UPDATE SET docs = greatest(document_stats.docs + $3, 0)`, source, family, sign); err != nil {
		return err
	}
	for _, it := range items {
		if _, err := tx.Exec(ctx, `INSERT INTO keyword_stats (source, family, keyword_id, docs, occurrences)
			SELECT $1, $2, $3, greatest($4, 0), greatest($5, 0) WHERE EXISTS (SELECT 1 FROM keywords WHERE id = $3)
			ON CONFLICT (source, family, keyword_id) DO UPDATE SET docs = greatest(keyword_stats.docs + $4, 0),
			  occurrences = greatest(keyword_stats.occurrences + $5, 0)`,
			source, family, it.ID, sign, sign*it.Count); err != nil {
			return err
		}
	}
	return nil
}

// setScanSkills stores the keywords and family of a finished analysis, and
// counts the CV in the statistics the first time.
func setScanSkills(ctx context.Context, tx pgx.Tx, scanID string, res RunResult) error {
	items := toStored(res.Skills)
	data, _ := json.Marshal(items)
	scores, _ := json.Marshal(res.FamilyScores)
	var statsFamily *string
	var override *string
	if err := tx.QueryRow(ctx, `UPDATE scans SET skills = $2, family = $3, family_scores = $4 WHERE id = $1
		RETURNING stats_family, family_override`, scanID, data, res.Family, scores).Scan(&statsFamily, &override); err != nil {
		return notFound(err)
	}
	if statsFamily != nil {
		return nil // already counted (an earlier analysis of the same CV)
	}
	family := res.Family
	if override != nil && *override != "" {
		family = *override
	}
	if err := addStats(ctx, tx, "cv", family, items, 1); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE scans SET stats_family = $2 WHERE id = $1`, scanID, family)
	return err
}

// SetFamily records the user's choice of job family, and moves the CV's
// counts to that family in the statistics.
func (s *Store) SetFamily(ctx context.Context, scanID string, o Owner, family string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var raw json.RawMessage
	var counted *string
	err = tx.QueryRow(ctx, `SELECT skills, stats_family FROM scans WHERE id = $1 AND `+ownerClause("$2", "$3")+` FOR UPDATE`,
		scanID, o.UserID, o.ClaimHash).Scan(&raw, &counted)
	if err != nil {
		return notFound(err)
	}
	var items []StoredSkill
	_ = json.Unmarshal(raw, &items)
	if counted != nil && *counted != family {
		if err := addStats(ctx, tx, "cv", *counted, items, -1); err != nil {
			return err
		}
		if err := addStats(ctx, tx, "cv", family, items, 1); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE scans SET stats_family = $2 WHERE id = $1`, scanID, family); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE scans SET family_override = $2 WHERE id = $1`, scanID, family); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// SetJobSkills stores the keywords and family of the job ad pasted on a scan,
// and counts the ad in the job statistics.
func (s *Store) SetJobSkills(ctx context.Context, scanID string, hits []skills.Hit, family string) error {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	items := toStored(hits)
	data, _ := json.Marshal(items)
	if _, err := tx.Exec(ctx, `UPDATE scans SET job_skills = $2, job_family = $3 WHERE id = $1`, scanID, data, family); err != nil {
		return err
	}
	if err := addStats(ctx, tx, "job", family, items, 1); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// KeywordStat is a keyword's frequency among the documents of a family.
type KeywordStat struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Docs        int    `json:"docs"`        // documents that mention it
	Occurrences int64  `json:"occurrences"` // mentions in total
}

// FamilyCount is the number of documents of a family.
type FamilyCount struct {
	Family string `json:"family"`
	Docs   int    `json:"docs"`
}

// DocumentCounts returns the number of documents per family ("" = all).
func (s *Store) DocumentCounts(ctx context.Context, source string) ([]FamilyCount, error) {
	rows, err := s.Pool.Query(ctx, `SELECT family, docs FROM document_stats WHERE source = $1 AND docs > 0 ORDER BY docs DESC`, source)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (FamilyCount, error) {
		var f FamilyCount
		return f, r.Scan(&f.Family, &f.Docs)
	})
}

// TopKeywords lists the most frequent keywords of a family ("" = every
// family), optionally of one kind.
func (s *Store) TopKeywords(ctx context.Context, source, family, kind string, limit int) ([]KeywordStat, error) {
	rows, err := s.Pool.Query(ctx, `SELECT k.id, k.name, k.kind, sum(st.docs)::int, sum(st.occurrences)::bigint
		FROM keyword_stats st JOIN keywords k ON k.id = st.keyword_id
		WHERE st.source = $1 AND ($2 = '' OR st.family = $2) AND ($3 = '' OR k.kind = $3) AND st.docs > 0
		GROUP BY k.id, k.name, k.kind ORDER BY 4 DESC, 2 LIMIT $4`, source, family, kind, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (KeywordStat, error) {
		var k KeywordStat
		return k, r.Scan(&k.ID, &k.Name, &k.Kind, &k.Docs, &k.Occurrences)
	})
}

// KeywordDocs returns, for the given keywords, how many documents of the
// family (and of all families) mention each one.
func (s *Store) KeywordDocs(ctx context.Context, source, family string, ids []string) (inFamily, overall map[string]int, err error) {
	inFamily, overall = map[string]int{}, map[string]int{}
	rows, err := s.Pool.Query(ctx, `SELECT keyword_id, family, docs FROM keyword_stats
		WHERE source = $1 AND keyword_id = ANY($2)`, source, ids)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, fam string
		var n int
		if err := rows.Scan(&id, &fam, &n); err != nil {
			return nil, nil, err
		}
		overall[id] += n
		if fam == family {
			inFamily[id] = n
		}
	}
	return inFamily, overall, rows.Err()
}

// UseCaptcha marks a solved challenge as used; false if it already was.
func (s *Store) UseCaptcha(ctx context.Context, signature string, expires time.Time) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO captcha_used (signature, expires_at) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
		signature, expires)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// PurgeCaptcha forgets expired challenges (housekeeping).
func (s *Store) PurgeCaptcha(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `DELETE FROM captcha_used WHERE expires_at < now()`)
	return err
}
