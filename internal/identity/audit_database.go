package identity

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ---- PostgreSQL ----

const auditColumns = `id, at, action, result, actor_kind, actor_id, actor_name, target_kind, target_id, target_name, detail, address, request_id, session_id`

func (p *postgresTx) AppendAudit(e AuditEntry) {
	if p.poisoned() {
		return
	}
	_, err := p.exec(`INSERT INTO audit_log (`+auditColumns+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)`,
		e.ID, e.At, string(e.Action), e.Result, e.Actor.Kind, e.Actor.ID, e.Actor.Name, e.Target.Kind, e.Target.ID, e.Target.Name, e.Detail, e.Address, e.RequestID, e.SessionID)
	p.fail(err)
}

// postgresAuditWhere contains only fixed SQL; every value is a parameter.
func postgresAuditWhere(f AuditFilter) (string, []any) {
	conditions, args := []string{"true"}, []any{}
	add := func(condition string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if f.Action != "" {
		add("action = $%d", string(f.Action))
	}
	if f.Result != "" {
		add("result = $%d", f.Result)
	}
	if !f.From.IsZero() {
		add("at >= $%d", f.From)
	}
	if !f.To.IsZero() {
		add("at < $%d", f.To)
	}
	for _, word := range strings.Fields(f.Query) {
		add("strpos(lower(concat_ws(E'\\n', actor_id, actor_name, target_id, target_name, detail, address, request_id, session_id)), lower($%d::text)) > 0", word)
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

func (p *postgresTx) CountAuditEntries(f AuditFilter) (int, error) {
	where, args := postgresAuditWhere(f)
	total := 0
	err := p.queryRow(`SELECT count(*) FROM audit_log`+where, args...).Scan(&total)
	return total, err
}

func (p *postgresTx) CountAuditByHour(f AuditFilter) (map[int]int, error) {
	where, args := postgresAuditWhere(f)
	args = append(args, f.From)
	rows, err := p.query(fmt.Sprintf(`SELECT floor(extract(epoch FROM at - $%d::timestamptz) / 3600)::int, count(*) FROM audit_log`, len(args))+where+` GROUP BY 1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[int]int{}
	for rows.Next() {
		var hour, count int
		if err := rows.Scan(&hour, &count); err != nil {
			return nil, err
		}
		counts[hour] = count
	}
	return counts, rows.Err()
}

func (p *postgresTx) AuditEntries(f AuditFilter, offset, limit int) ([]AuditEntry, error) {
	where, args := postgresAuditWhere(f)
	args = append(args, limit, offset)
	rows, err := p.query(`SELECT `+auditColumns+` FROM audit_log`+where+fmt.Sprintf(` ORDER BY id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Action, &e.Result, &e.Actor.Kind, &e.Actor.ID, &e.Actor.Name, &e.Target.Kind, &e.Target.ID, &e.Target.Name, &e.Detail, &e.Address, &e.RequestID, &e.SessionID); err != nil {
			return nil, err
		}
		e.At = e.At.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

func (p *postgresTx) PruneAudit(before time.Time) (int, error) {
	tag, err := p.exec(`DELETE FROM audit_log WHERE at < $1`, before)
	return int(tag.RowsAffected()), err
}

// ---- MongoDB ----

type auditDoc struct {
	ID        string      `bson:"_id"`
	At        time.Time   `bson:"at"`
	Action    AuditAction `bson:"action"`
	Result    string      `bson:"result"`
	Actor     AuditParty  `bson:"actor"`
	Target    AuditParty  `bson:"target"`
	Detail    string      `bson:"detail,omitempty"`
	Address   string      `bson:"address,omitempty"`
	RequestID string      `bson:"requestId,omitempty"`
	SessionID string      `bson:"sessionId,omitempty"`
}

func (m *mongoTx) AppendAudit(e AuditEntry) {
	if m.poisoned() {
		return
	}
	_, err := m.replaceOne(m.store.auditLog, bson.D{{Key: "_id", Value: e.ID}}, auditDoc(e), options.Replace().SetUpsert(true))
	m.fail(err)
}

func mongoAuditFilter(f AuditFilter) bson.D {
	filter := bson.D{}
	if f.Action != "" {
		filter = append(filter, bson.E{Key: "action", Value: f.Action})
	}
	if f.Result != "" {
		filter = append(filter, bson.E{Key: "result", Value: f.Result})
	}
	at := bson.D{}
	if !f.From.IsZero() {
		at = append(at, bson.E{Key: "$gte", Value: f.From})
	}
	if !f.To.IsZero() {
		at = append(at, bson.E{Key: "$lt", Value: f.To})
	}
	if len(at) > 0 {
		filter = append(filter, bson.E{Key: "at", Value: at})
	}
	words := bson.A{}
	for _, word := range strings.Fields(f.Query) {
		pattern := bson.Regex{Pattern: regexp.QuoteMeta(word), Options: "i"}
		any := bson.A{}
		for _, field := range []string{"actor.id", "actor.name", "target.id", "target.name", "detail", "address", "requestId", "sessionId"} {
			any = append(any, bson.D{{Key: field, Value: pattern}})
		}
		words = append(words, bson.D{{Key: "$or", Value: any}})
	}
	if len(words) > 0 {
		filter = append(filter, bson.E{Key: "$and", Value: words})
	}
	return filter
}

func (m *mongoTx) CountAuditEntries(f AuditFilter) (int, error) {
	total, err := m.countDocuments(m.store.auditLog, mongoAuditFilter(f))
	return int(total), err
}

func (m *mongoTx) CountAuditByHour(f AuditFilter) (map[int]int, error) {
	hour := bson.D{{Key: "$toInt", Value: bson.D{{Key: "$floor", Value: bson.D{{Key: "$divide", Value: bson.A{
		bson.D{{Key: "$subtract", Value: bson.A{"$at", f.From}}}, time.Hour.Milliseconds(),
	}}}}}}}
	cursor, err := m.aggregate(m.store.auditLog, bson.A{
		bson.D{{Key: "$match", Value: mongoAuditFilter(f)}},
		bson.D{{Key: "$group", Value: bson.D{{Key: "_id", Value: hour}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return nil, err
	}
	defer cursor.close()
	counts := map[int]int{}
	for cursor.next() {
		var d struct {
			Hour  int `bson:"_id"`
			Count int `bson:"count"`
		}
		if err := cursor.Decode(&d); err != nil {
			return nil, err
		}
		counts[d.Hour] = d.Count
	}
	return counts, cursor.Err()
}

func (m *mongoTx) AuditEntries(f AuditFilter, offset, limit int) ([]AuditEntry, error) {
	cursor, err := m.find(m.store.auditLog, mongoAuditFilter(f), options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetSkip(int64(offset)).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	defer cursor.close()
	out := []AuditEntry{}
	for cursor.next() {
		var d auditDoc
		if err := cursor.Decode(&d); err != nil {
			return nil, err
		}
		d.At = d.At.UTC()
		out = append(out, AuditEntry(d))
	}
	return out, cursor.Err()
}

func (m *mongoTx) PruneAudit(before time.Time) (int, error) {
	result, err := m.deleteMany(m.store.auditLog, bson.D{{Key: "at", Value: bson.D{{Key: "$lt", Value: before}}}})
	if err != nil {
		return 0, err
	}
	return int(result.DeletedCount), nil
}
