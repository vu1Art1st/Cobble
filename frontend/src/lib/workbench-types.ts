export type Route="overview"|"conversations"|"tasks"|"challenges"|"contest-import"|"graph"|"reports"|"evidence"|"workspace"|"tools"|"agent-tools"|"models"|"mcp"|"skills"|"agents"|"legacy-agents"|"agent-settings"|"settings"|"audit"|"login"|"setup";
export interface Project{id:string;name:string;description:string;status:string;environment:"production"|"test";revision:number;createdAt:string;updatedAt:string;defaultModelId:string|null;defaultAgentId:string|null}
export interface Session{id:string;title:string;projectId:string;challengeId:string;caseId:string;taskId:string;updatedAt:string;status:string;model:string;agent:string;tokens:number|null;turnCount:number;lastTurnStatus:string|null;lastFinishReason:string|null;titleIsOperatorSet:boolean;inputTokens:number|null;outputTokens:number|null;callCount:number|null;provider:string|null;modelProfileId:string|null}
/** The runtime's own accounting for one turn, as persisted on the turn row. */
export interface TurnUsage{totalTokens:number|null;inputTokens:number|null;outputTokens:number|null;model:string|null;provider:string|null}
export interface Turn{id:string;taskId:string;sessionId:string;turnNo:number;role:string;inputSummary:string;status:string;finishReason:string|null;cancelRequested:boolean;llmCallId:string|null;toolRunIds:string[];createdAt:string|null;usage:TurnUsage}
export interface TurnMessage{id:string;turnId:string;seq:number;role:string;content:string;truncated:boolean;createdAt:string}
/** What the backend actually offers, probed rather than assumed. */
/** `available` is null when the surface has not been exercised yet: neither blocked nor proven. */
export interface Capability{key:string;label:string;available:boolean|null;endpoint:string;reason:string;requestId?:string}
export interface Message{id:string;sessionId:string;role:"user"|"assistant";content:string;time:string;evidenceIds?:string[];reportId?:string;toolRun?:ToolRun;approval?:Approval}
export interface ToolRun{id:string;name:string;action:string;duration:string;summary:string}
export interface Approval{id:string;caseId:string;tool:string;action:string;reason:string;argumentsSha256:string;status:"pending"|"approved"|"rejected"}
export interface Task{id:string;projectId:string;challengeId:string;sessionId:string;caseId:string;goal:string;status:string;model:string;turns:number|null;tokens:number|null;duration:string;updatedAt:string;canPause:boolean;canResume:boolean;canCancel:boolean;canRetry:boolean;canPauseKnown:boolean;lastTurnStatus:string|null;error?:string}
export interface Challenge{id:string;projectId:string;title:string;source:string;project:string;category:string;description:string;points:number|null;status:string;attachments:number|null;flagFormat:string;attempts:number|null;sessionId:string|null;submission:string;environment:"production"|"test";caseIds:string[];revision:number;externalId:string|null}
/** What the durable event stream said about one report's lease. Observed, not inferred. */
export interface LeaseObservation{kind:"taken_over"|"reclaimed"|"lost";holder:string;displacedAttempt:number|null;observedAt:string}
export interface Report{id:string;caseId:string;taskId:string;title:string;challengeId:string|null;sessionId:string;version:number|null;updatedAt:string;status:string;generationMode:string|null;attemptCount:number;error?:unknown;failure?:Record<string,unknown>;evidenceIds:string[];toolRunIds:string[];candidateFlag:string|null;content:string;contentError?:unknown}
export interface Evidence{id:string;challengeId:string;caseId:string;artifactId:string;type:"artifact"|"observation"|"candidate";title:string;locator:string;summary:string;source:string;toolRunId:string;sessionId:string;confidence:"observed"|"inferred"|"assumed";createdAt:string;content:string;contentError?:unknown}
export type ModelHealthStatus="unknown"|"healthy"|"degraded"|"failing";
export interface ModelProfile{id:string;name:string;provider:string;format:"openai"|"anthropic"|"openai-responses";baseUrl:string;model:string;credentialHint:string;contextWindow:number;maxTokens:number;reasoning:"low"|"medium"|"high";thinkingType:"disabled"|"enabled";requestTimeout:number;timeout:number;retries:number;rateLimit:number|null;ratePerSecond:number|null;proxy:string;scope:"global"|"project";projectId:string;isDefault:boolean;enabled:boolean;status:ModelHealthStatus;revision:number;lastError?:string;checkedAt?:string|null;latencyMs?:number|null;cooldownUntil?:string|null}
export interface McpServer{id:string;name:string;transport:"http"|"sse"|"stdio";endpoint:string;enabled:boolean;status:ModelHealthStatus;tools:string[];calls:number|null;failureRate:number|null;revision:number;commandConfigured:boolean;lastError?:string;checkedAt?:string|null;latencyMs?:number|null}
export interface AgentProfile{id:string;name:string;role:string;description:string;modelId:string;prompt:string;tools:string[];tokenBudget:number;timeout:number;concurrency:number;subagents:number;readonly:boolean;version:number;revision:number;enabled:boolean}
export interface Tool{id:string;name:string;category:string;description:string;status:string;source:"native"|"mcp";calls:number|null;successRate:number|null;allowlisted:boolean}
export interface SettingsField{field:string;writable:boolean;value:string|null;reason:string;owner:string}
/**
 * The workspace settings the backend enforces. `values` holds only the writable
 * fields; `fields` reports every field the screen asked about, including the ones
 * the backend refuses to write and the interface that owns each.
 */
export interface Settings{environment:"production"|"test";revision:number;values:Record<string,number>;fields:SettingsField[];updatedAt:string}
/** A Case the operator may open a conversation in. */
export interface CaseSummary{id:string;name:string;projectId:string;challengeId:string;environment:"production"|"test"}
/** One persisted governed ToolRun, as the backend projects it. */
export interface ToolRunDetail{id:string;caseId:string;taskId:string|null;tool:string;action:string;status:string;requestSha:string;elapsedMs:number|null;summary:string;error:string|null;truncated:boolean;originalSize:number}
export interface WorkbenchData{projects:Project[];cases:CaseSummary[];sessions:Session[];messages:Message[];tasks:Task[];challenges:Challenge[];reports:Report[];evidence:Evidence[];models:ModelProfile[];mcp:McpServer[];agents:AgentProfile[];tools:Tool[];toolRuns:ToolRunDetail[];settings:Settings|null;settingsError?:unknown;dashboard:Dashboard|null;approvals:Approval[];capabilities:Capability[]}
export interface Dashboard{environment:string;project_count:number;challenge_count:number;solved_challenge_count:number;case_count:number;task_count:number;active_task_count:number;completed_task_count:number;failed_task_count:number;evidence_count:number;tool_run_count:number;pending_approval_count:number;input_tokens:number;output_tokens:number;total_tokens:number;cache_read_tokens:number}
export const unsupported=(resource:string):never=>{throw new Error(`${resource} is not available in the current backend. No local state was changed.`)};
export interface ValidationResult{valid:boolean;healthy:boolean;tools:Record<string,unknown>[];errors:string[];details?:Record<string,unknown>}

export interface FlagDerivation{sourceFactId:number;relation:string;confidence:number;detail:string}
export interface CandidateFlag{id:number;flag:string;body:string;status:string;directVerified:boolean;sourceFactId:number;derivations:FlagDerivation[]}
export interface FlagSubmission{id:number;flag:string;status:string;score:number}
export interface FlagLedger{challengeId:string;candidates:CandidateFlag[];submissions:FlagSubmission[]}
