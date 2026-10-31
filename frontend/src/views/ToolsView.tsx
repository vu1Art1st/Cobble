import { useMemo, useState } from "react";
import { Archive, Binary, Braces, FileSearch, Globe2, KeyRound, Network, Search, TerminalSquare, Wrench } from "lucide-react";
import { EmptyState } from "@/components/ui/EmptyState";
import { StatusPill } from "@/components/ui/StatusPill";
const groups = [
  { name: "基础分析", icon: FileSearch, tools: [["file", "附件类型与签名"], ["strings", "字符串与编码提取"], ["xxd", "十六进制查看"], ["python_script", "受控 Python 分析"]] },
  { name: "逆向", icon: Binary, tools: [["readelf / objdump", "ELF、PE 与反汇编"], ["radare2 / rabin2", "二进制静态分析"], ["Ghidra", "反编译与函数分析"], ["upx / binwalk", "脱壳与固件提取"]] },
  { name: "流量", icon: Network, tools: [["tshark", "协议解析与会话提取"], ["capinfos", "PCAP 附件统计"], ["scapy", "数据包读取与构造"]] },
  { name: "Crypto", icon: KeyRound, tools: [["python_crypto", "密码算法与编码分析"], ["Sage 工具链", "数学与格分析"]] },
  { name: "Web", icon: Globe2, tools: [["curl", "HTTP 请求与响应"], ["web.fetch", "受控网络请求"]] },
  { name: "取证", icon: Archive, tools: [["exiftool", "附件元数据"], ["zbar", "二维码识别"], ["binwalk", "嵌入数据提取"], ["log_analysis", "日志检索"]] },
  { name: "压缩包", icon: Braces, tools: [["unzip / tar / 7z", "归档检查与解压"]] },
  { name: "执行", icon: TerminalSquare, tools: [["shell.run", "白名单工具执行"], ["subagent", "独立题目分析"]] },
];
export function ToolsView(): JSX.Element {
  const [search, setSearch] = useState("");
  const filtered = useMemo(() => groups.map((group) => ({ ...group, tools: group.tools.filter(([name, description]) => `${name} ${description}`.toLowerCase().includes(search.toLowerCase())) })).filter((group) => group.tools.length), [search]);
  return <div className="thin-scrollbar min-h-0 flex-1 overflow-auto"><div className="mx-auto max-w-6xl p-6 max-md:p-4"><header className="flex flex-wrap items-center gap-3 border-b border-border pb-5"><Wrench className="h-5 w-5 text-primary" /><h1 className="text-xl font-bold">CTF 工具目录</h1><StatusPill tone="success">Cobble 工具链</StatusPill><div className="ml-auto flex h-9 w-64 items-center gap-2 rounded-md border border-input bg-card px-3 max-md:w-full"><Search className="h-4 w-4 text-muted-foreground" /><input aria-label="搜索 CTF 工具" value={search} onChange={(event) => setSearch(event.target.value)} className="min-w-0 flex-1 bg-transparent text-xs outline-none" placeholder="搜索工具" /></div></header><div className="mt-6 grid gap-4 md:grid-cols-2">{filtered.map((group) => { const Icon = group.icon; return <section key={group.name} className="overflow-hidden rounded-lg border border-border bg-card"><header className="flex items-center gap-2 border-b border-border px-4 py-3"><Icon className="h-4 w-4 text-primary" /><h2 className="text-sm font-semibold">{group.name}</h2><span className="ml-auto text-xs text-muted-foreground">{group.tools.length}</span></header>{group.tools.map(([name, description]) => <div key={name} className="flex items-center gap-4 border-b border-border px-4 py-3 last:border-0"><span className="min-w-0 flex-1 truncate font-mono text-xs">{name}</span><span className="text-xs text-muted-foreground">{description}</span></div>)}</section>; })}</div>{filtered.length === 0 ? <EmptyState icon={Search} title="没有匹配工具" /> : null}</div></div>;
}