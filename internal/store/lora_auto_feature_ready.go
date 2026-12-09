package store

import "context"

// These recorded migrations form one release contract.
// 125/126 are provisional fixture identities only, not a rollout order.
// An eventual rollout must renumber every unpublished dependency as a single
// topologically ordered catalog (e.g. previews before their approvals). Until then,
// deployed 106 and candidate 107 cannot be replaced by draft records.
// Standalone test tables are not evidence that a deployed database has the complete feature schema.
func (s *Store) AutoLoraFeatureSchemaReady(ctx context.Context) (bool, error) {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE (version,name) IN (
 (104,'lora_auto_verification_progress'),(105,'lora_auto_verification_plans'),
 (106,'character_dataset_access'),(107,'ordinary_mining_resume_claim'),
 (125,'lora_auto_verification_inference'),(126,'lora_private_previews'),
 (108,'lora_auto_verification_finalization'),(109,'lora_private_approvals'),
 (110,'lora_auto_vision_items'),(111,'lora_deletion_barrier'),(112,'lora_auto_eligible_count'),
 (113,'lora_auto_input_plan'),(114,'lora_auto_vision_mining_pause'),
 (115,'lora_auto_vision_mining_evidence'),(116,'lora_auto_budget_reservations'),
 (117,'lora_auto_vision_barrier_intent'),(118,'lora_vision_mining_gpu_permit'),
 (119,'lora_auto_budget_schedule'),(120,'gpu_mining_preparation'),
 (121,'auto_vision_waiting_stop'),(122,'gpu_admission_durable_fence'),
 (123,'auto_vision_resume_intent'))`).Scan(&count)
	return err == nil && count == 22, err
}
