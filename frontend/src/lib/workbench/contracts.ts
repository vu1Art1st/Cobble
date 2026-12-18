export interface CaseDto{id:string;name:string;scope:string;status:string;project_id:string;challenge_id:string;environment:string;created_at:string;updated_at:string}
export interface ProjectDto{id:string;schema_version:string;name:string;description:string;status:string;environment:string;default_model_id:string|null;default_agent_id:string|null;default_case_id:string|null;source:string;external_id:string|null;source_id:string;source_hash:string;projection_version:string;revision:number;created_at:string;updated_at:string}
export interface DashboardDto{environment:string;project_count:number;challenge_count:number;solved_challenge_count:number;case_count:number;task_count:number;active_task_count:number;completed_task_count:number;failed_task_count:number;evidence_count:number;tool_run_count:number;pending_approval_count:number;input_tokens:number;output_tokens:number;total_tokens:number;cache_read_tokens:number}
export interface SessionDto{id:string;case_id:string;project_id:string;challenge_id:string;task_id:string;role:string;status:string;created_at:string;updated_at:string;last_run_at:string|null}
export interface TaskDto{id:string;case_id:string;project_id:string;challenge_id:string;goal:string;status:string;created_at:string;updated_at:string}
export interface ChallengeDto{id:string;challenge_id:string;schema_version:string;project_id:string;environment:string;source:string;external_id:string|null;title:string;category:string;description:string;score:number;status:string;flag_format:string;submission_policy:Record<string,unknown>;attachment_ids:string[];case_ids:string[];source_id:string;source_hash:string;projection_version:string;revision:number;created_at:string;updated_at:string}
export interface ReportDto{id:string;case_id:string;challenge_id:string|null;task_id:string;session_id:string|null;agent_profile_id:string;title:string;status:string;version:number|null;artifact_id:string|null;evidence_ids:string[];failure:Record<string,unknown>|null;generation_mode:string|null;attempt_count:number;created_at:string;updated_at:string;generated_at:string|null}
export interface EvidenceDto{id:string;case_id:string;artifact_id:string;chunk_id:string|null;confidence:string;locator:string;note:string;created_at:string}
export interface ToolRunDto{id:string;case_id:string;task_id:string|null;tool:string;action:string;risk:string;status:string;requester:string;request_sha256:string;result:Record<string,unknown>|null;error:Record<string,unknown>|null;created_at:string;elapsed_ms:number|null}
export interface ApprovalDto{id:string;case_id:string;run_id:string;tool:string;action:string;risk:string;arguments_summary:string;arguments_sha256:string;status:string;reason:string}
export interface ModelProfileDto{id:string;name:string;provider:string;format?:string;base_url:string;model:string;context_window:number;max_tokens:number;reasoning_effort:string|null;thinking_type?:string;request_timeout_seconds?:number;idle_timeout_seconds:number;max_retries:number;rate_limit_per_minute?:number|null;rate_per_second?:number|null;proxy?:string|null;is_default?:boolean;scope?:string;project_id?:string|null;enabled:boolean;revision:number;status?:string;last_error?:string|null;checked_at?:string|null;latency_ms?:number|null;cooldown_until?:string|null;credential_configured:boolean;credential_hint:string|null}
export interface McpServerDto{id:string;name:string;transport:string;command_configured:boolean;url:string|null;enabled:boolean;revision:number;timeout_seconds:number;max_concurrency:number;failure_threshold:number;cooldown_seconds:number;status?:string;last_error?:string|null;checked_at?:string|null;latency_ms?:number|null}
export interface AgentProfileDto{id:string;name:string;role:string;system_prompt:string;model_profile_id:string;tool_allowlist:string[];budget_tokens:number;timeout_seconds:number;max_concurrency:number;max_children:number;permission_mode:string;enabled:boolean;revision:number}
export interface ValidationDto{valid:boolean;healthy:boolean;tools:Record<string,unknown>[];errors:string[];details?:Record<string,unknown>}
export interface TaskDetailDto{id:string;case_id:string;schema_version:string;goal:string;status:string;created_at:string;updated_at:string;can_pause:boolean;can_resume:boolean;can_cancel:boolean;can_retry:boolean}
export interface SessionUsageDto{call_count:number;input_tokens:number;output_tokens:number;total_tokens:number;provider:string|null;model:string|null;model_profile_id:string|null}
export interface SessionDetailDto{id:string;case_id:string;task_id:string;project_id:string;challenge_id:string;title:string|null;role:string;status:string;turn_count:number;last_turn_id:string|null;last_turn_status:string|null;last_finish_reason:string|null;error:Record<string,unknown>;usage:SessionUsageDto}
export interface TurnDto{id:string;case_id:string;task_id:string;session_id:string;turn_no:number;role:string;input_summary:string;status:string;finish_reason:string|null;usage:Record<string,unknown>;llm_call_id:string|null;tool_run_ids:string[];cancel_requested_at?:string|null;created_at?:string;finished_at?:string|null}
export interface TurnMessageDto{id:string;turn_id:string;seq:number;role:string;content:string;truncated:boolean;created_at:string}
export interface SettingsFieldDto{field:string;writable:boolean;value:string|null;reason:string;owner:string}
export interface WorkspaceSettingsDto{environment:string;revision:number;values:Record<string,number>;fields:SettingsFieldDto[];updated_at:string}
export interface WorkspaceSettingsVersionDto{id:string;settings_id:string;revision:number;values:Record<string,number>;actor:string;created_at:string}
export interface ToolDefinitionDto{id:string;source:string;name:string;namespace:string;category:string;risk:string;lane:string|null;writer:boolean|null;idempotent:boolean|null;arguments_model:string|null;timeout_ms:number|null;description:string;input_schema?:Record<string,unknown>|null;schema_sha256:string|null;allowlist_status:string;execution_allowed:boolean;server_id:string|null;revision:number|null;approved_by:string|null;approved_at:string|null;rejection_reason:string|null;updated_at:string|null}
export interface ConfigurationVersionDto{resource_id:string;kind:string;revision:number;validation:Record<string,unknown>;created_at:string}
import { enumLabel, formatDateTime, t } from "@/i18n";
export const dateLabel=(value:string):string=>formatDateTime(value);
export const statusLabel=(value:string):string=>enumLabel(value);
export function failureText(failure:Record<string,unknown>|null):string{
  if(!failure)return t("format.noFailureDetails");
  return Object.entries(failure).map(([key,value])=>`${key}: ${typeof value==="string"?value:JSON.stringify(value)}`).join(" | ");
}
export const reasoning=(value:string|null):"low"|"medium"|"high"=>value==="low"||value==="high"?value:"medium";
export const confidence=(value:string):"observed"|"inferred"|"assumed"=>value==="observed"||value==="assumed"?value:"inferred";
export const transport=(value:string):"http"|"sse"|"stdio"=>value==="stdio"||value==="sse"?value:"http";
export const permission=(value:string):"read_only"|"executable"=>value==="executable"?"executable":"read_only";
export const jsonText=(value:Record<string,unknown>|null):string=>value?JSON.stringify(value,null,2):t("format.noResultRecorded");

export interface FlagDerivationDto{source_fact_id:number;relation:string;confidence:number;detail:string}
export interface CandidateFlagDto{id:number;challenge_id:string;source_fact_id:number;flag:string;body:string;status:string;direct_verified:boolean;derivations:FlagDerivationDto[]}
export interface FlagSubmissionDto{id:number;challenge_id:string;flag:string;status:string;score:number}
export interface FlagLedgerDto{challenge_id:string;candidates:CandidateFlagDto[];submissions:FlagSubmissionDto[]}
/** Phase 4A write requests: the operator proposes, core decides. */
export interface CandidateCreateRequest{source_fact_id:number;flag:string;body:string}
export interface CandidateGroundingDto{grounded:boolean;status:string;candidate:CandidateFlagDto}
/** Phase 4B: a reviewer decision is bound to the reviewed schema by its etag. */
export interface McpToolDecisionDto{definition:ToolDefinitionDto;etag:string;changed:boolean}
export interface McpToolCallRequest{case_id:string;task_id?:string;definition_id:string;tool_name:string;arguments:Record<string,unknown>;timeout_ms?:number}
/** The uniform tool-result envelope core returns for one governed call. */
export interface ToolCallResultDto{schema_version:string;ok:boolean;run_id:string;status:string;tool:string;action:string;summary:string;facts:Record<string,unknown>;artifacts:Array<Record<string,unknown>>;preview:string[];truncated:boolean;original_size:number;warnings:string[];next:string[];usage:Record<string,unknown>;error:Record<string,unknown>|null;approval_id:string|null}
/** The global (case-less) audit chain, where MCP tool decisions are recorded. */
export interface GlobalAuditEventDto{id:string;seq:number;kind:string;actor:string;payload:Record<string,unknown>;event_hash:string;created_at:string}
export interface AuditVerificationDto{ok:boolean;event_count:number;last_seq:number;last_hash:string|null;first_bad_seq:number|null;reason:string|null}
export interface GlobalAuditDto{events:GlobalAuditEventDto[];verification:AuditVerificationDto}
export interface BundleFileRequest{filename:string;mime_type:string;content_base64:string}
export interface ChallengeImportRequest{project_id:string;case_name:string;source_id?:string;title:string;category?:string;description?:string;score?:number;flag_format?:string;files?:BundleFileRequest[]}
export interface ChallengeImportResponseDto{challenge:ChallengeDto;case_id:string;attachment_ids:string[];import_status:string}

/** Phase 5 2B: explicit reopen appends one external feedback fact in core. */
export interface ChallengeReopenRequest{reason:string;source?:string}
export interface ChallengeReopenResponse{challenge:ChallengeDto;reopened:boolean;feedback_fact_id:number;feedback_fact_source:string;feedback_fact_content:string}
