package database

// Staged only: encrypted legacy catalogs must be authenticated by the planner
// before their eligible count can be recovered. Not registered for production.
var loraAutoEligibleCountMigration = migration{version: 112, name: "lora_auto_eligible_count", statements: []string{
	`ALTER TABLE lora_auto_verification_plans ADD COLUMN eligible_count INTEGER`,
	`ALTER TABLE lora_auto_verification_plans ADD CONSTRAINT lora_auto_eligible_count_check CHECK (
 eligible_count IS NULL OR (catalog_sha256 IS NOT NULL AND catalog_count IS NOT NULL AND eligible_count BETWEEN 0 AND catalog_count)
)`,
	`CREATE FUNCTION protect_lora_auto_eligible_count() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN
  IF OLD.eligible_count IS NOT NULL AND NEW.eligible_count IS DISTINCT FROM OLD.eligible_count THEN
   RAISE EXCEPTION 'eligible model count is immutable' USING ERRCODE='23514';
  END IF;
  RETURN NEW;
 END $$`,
	`CREATE TRIGGER lora_auto_eligible_count_immutable BEFORE UPDATE OF eligible_count ON lora_auto_verification_plans FOR EACH ROW EXECUTE FUNCTION protect_lora_auto_eligible_count()`,
}}
