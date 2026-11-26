CREATE TABLE capacity_counters(scope text PRIMARY KEY, outstanding bigint NOT NULL CHECK(outstanding>=0));
INSERT INTO capacity_counters SELECT 'global',count(*) FROM requests WHERE state IN ('queued','retry_wait','leased','sending');
INSERT INTO capacity_counters SELECT 'tenant:'||tenant_id,count(*) FROM requests WHERE state IN ('queued','retry_wait','leased','sending') GROUP BY tenant_id;
CREATE TABLE storage_counter(id boolean PRIMARY KEY DEFAULT true CHECK(id), bytes bigint NOT NULL CHECK(bytes>=0));
INSERT INTO storage_counter VALUES(true,COALESCE((SELECT sum(octet_length(ciphertext)) FROM payloads),0)+COALESCE((SELECT sum(octet_length(ciphertext)) FROM results),0)+COALESCE((SELECT sum(octet_length(content)) FROM exports),0));
CREATE FUNCTION maintain_capacity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE before_count int:=0; after_count int:=0; owner_id text;
BEGIN
 IF TG_OP<>'INSERT' THEN before_count:=(OLD.state IN ('queued','retry_wait','leased','sending'))::int; owner_id:=OLD.tenant_id; END IF;
 IF TG_OP<>'DELETE' THEN after_count:=(NEW.state IN ('queued','retry_wait','leased','sending'))::int; owner_id:=NEW.tenant_id; END IF;
 IF TG_OP='UPDATE' AND OLD.tenant_id<>NEW.tenant_id THEN RAISE EXCEPTION 'immutable request tenant'; END IF;
 IF before_count<>after_count THEN
  UPDATE capacity_counters SET outstanding=outstanding+after_count-before_count WHERE scope='global';
  INSERT INTO capacity_counters VALUES('tenant:'||owner_id,0) ON CONFLICT DO NOTHING;
  UPDATE capacity_counters SET outstanding=outstanding+after_count-before_count WHERE scope='tenant:'||owner_id;
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER request_capacity AFTER INSERT OR UPDATE OR DELETE ON requests FOR EACH ROW EXECUTE FUNCTION maintain_capacity();
CREATE FUNCTION maintain_storage() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE before_bytes bigint:=0; after_bytes bigint:=0;
BEGIN
 IF TG_TABLE_NAME='exports' THEN
  IF TG_OP<>'INSERT' THEN before_bytes:=COALESCE(octet_length(OLD.content),0); END IF;
  IF TG_OP<>'DELETE' THEN after_bytes:=COALESCE(octet_length(NEW.content),0); END IF;
 ELSE
  IF TG_OP<>'INSERT' THEN before_bytes:=octet_length(OLD.ciphertext); END IF;
  IF TG_OP<>'DELETE' THEN after_bytes:=octet_length(NEW.ciphertext); END IF;
 END IF;
 IF before_bytes<>after_bytes THEN UPDATE storage_counter SET bytes=bytes+after_bytes-before_bytes WHERE id; END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER payload_storage AFTER INSERT OR UPDATE OR DELETE ON payloads FOR EACH ROW EXECUTE FUNCTION maintain_storage();
CREATE TRIGGER result_storage AFTER INSERT OR UPDATE OR DELETE ON results FOR EACH ROW EXECUTE FUNCTION maintain_storage();
CREATE TRIGGER export_storage AFTER INSERT OR UPDATE OR DELETE ON exports FOR EACH ROW EXECUTE FUNCTION maintain_storage();
INSERT INTO schema_migrations(version) VALUES(3);
