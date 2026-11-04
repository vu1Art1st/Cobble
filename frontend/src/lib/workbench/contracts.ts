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
export interface ModelProfileDto{id:string;name:string;provider:string;base_url:string;model:string;context_window:number;max_tokens:number;reasoning_effort:string|null;idle_timeout_seconds:number;max_retries:number;enabled:boolean;revision:number;credential_configured:boolean;credential_hint:string|null}
export interface McpServerDto{id:string;name:string;transport:string;command_configured:boolean;url:string|null;enabled:boolean;revision:number;timeout_seconds:number;max_concurrency:number;failure_threshold:number;cooldown_seconds:number}
export interface AgentProfileDto{id:string;name:string;role:string;system_prompt:string;model_profile_id:string;tool_allowlist:string[];budget_tokens:number;timeout_seconds:number;max_concurrency:number;max_children:number;permission_mode:string;enabled:boolean;revision:number}
export interface ValidationDto{valid:boolean;healthy:boolean;tools:Record<string,unknown>[];errors:string[]}
export const dateLabel=(value:string):string=>new Intl.DateTimeFormat(undefined,{dateStyle:"medium",timeStyle:"short"}).format(new Date(value));
export const statusLabel=(value:string):string=>value.replaceAll("_"," ");
export function failureText(failure:Record<string,unknown>|null):string{
  if(!failure)return "The backend did not supply failure details.";
  return Object.entries(failure).map(([key,value])=>`${key}: ${typeof value==="string"?value:JSON.stringify(value)}`).join(" | ");
}
export const reasoning=(value:string|null):"low"|"medium"|"high"=>value==="low"||value==="high"?value:"medium";
export const confidence=(value:string):"observed"|"inferred"|"assumed"=>value==="observed"||value==="assumed"?value:"inferred";
export const transport=(value:string):"http"|"sse"|"stdio"=>value==="stdio"||value==="sse"?value:"http";
export const permission=(value:string):"read_only"|"executable"=>value==="executable"?"executable":"read_only";
export const jsonText=(value:Record<string,unknown>|null):string=>value?JSON.stringify(value,null,2):"No result was recorded.";
