import { Circle, Smartphone, Wifi, ListTodo } from "lucide-react";
const todos = [
  { title: "APK 附件导入", description: "接入移动端题目附件管理", icon: Smartphone },
  { title: "JADX 反编译", description: "支持 Android 字节码分析", icon: Smartphone },
  { title: "ADB 设备连接", description: "纳入隔离题目运行环境", icon: Smartphone },
  { title: "Frida 动态分析", description: "纳入移动端逆向工具链", icon: Smartphone },
  { title: "PCAP 附件导入", description: "在题目页直接上传流量包", icon: Wifi },
  { title: "流量统计视图", description: "展示协议、端点和会话统计", icon: Wifi },
];
export function AuditView(): JSX.Element {
  return <div className="thin-scrollbar min-h-0 flex-1 overflow-auto"><div className="mx-auto max-w-5xl p-6 max-md:p-4"><header className="flex items-center gap-3 border-b border-border pb-5"><ListTodo className="h-5 w-5 text-primary" /><h1 className="text-xl font-bold">功能待办</h1></header><div className="mt-6 overflow-hidden rounded-lg border border-border bg-card">{todos.map((todo) => { const Icon = todo.icon; return <div key={todo.title} className="flex items-center gap-4 border-b border-border p-4 last:border-0"><Icon className="h-5 w-5 shrink-0 text-muted-foreground" /><div className="min-w-0 flex-1"><h2 className="text-sm font-semibold">{todo.title}</h2><p className="mt-1 text-xs text-muted-foreground">{todo.description}</p></div><span className="flex items-center gap-1.5 text-xs text-muted-foreground"><Circle className="h-3 w-3" />待办</span></div>; })}</div></div></div>;
}