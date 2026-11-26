package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

type MetadataPage struct {
	Records []json.RawMessage
	LastID  string
	LastAt  time.Time
	More    bool
}

func (s *Store) ListMetadata(ctx context.Context, tenant, kind, parent string, asof, before time.Time, beforeID string, limit int) (MetadataPage, error) {
	page := MetadataPage{Records: []json.RawMessage{}}
	var relation string
	switch kind {
	case "experiments":
		relation = `SELECT id,created_at,jsonb_build_object('id',id,'tenant_id',tenant_id,'name',name,'created_at',created_at) AS value FROM experiments WHERE tenant_id=$1 AND $2=''`
	case "runs":
		relation = `SELECT id,created_at,data AS value FROM runs WHERE tenant_id=$1 AND experiment_id::text=$2`
	case "batches":
		relation = `SELECT id,created_at,to_jsonb(batches) AS value FROM batches WHERE tenant_id=$1 AND $2=''`
	case "reports":
		relation = `SELECT r.id,r.as_of AS created_at,jsonb_build_object('id',r.id,'week_start',r.week_start,'week_end',r.week_end,'version',r.version,'as_of',r.as_of,'report',r.data,'delivery_status',COALESCE(o.state,'not_scheduled')) AS value FROM reports r LEFT JOIN mail_outbox o ON o.report_id=r.id WHERE r.recipient_id=$1 AND $2=''`
	default:
		return page, fmt.Errorf("unsupported listing")
	}
	rows, e := s.Reports.Query(ctx, `WITH source AS (`+relation+`) SELECT id::text,created_at,value FROM source WHERE created_at<=$3 AND (created_at,id::text)<($4,$5) ORDER BY created_at DESC,id DESC LIMIT $6`, tenant, parent, asof, before, beforeID, limit+1)
	if e != nil {
		return page, e
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var at time.Time
		var b []byte
		if e = rows.Scan(&id, &at, &b); e != nil {
			return page, e
		}
		if len(page.Records) == limit {
			page.More = true
			break
		}
		page.Records = append(page.Records, json.RawMessage(b))
		page.LastID = id
		page.LastAt = at
	}
	return page, rows.Err()
}
