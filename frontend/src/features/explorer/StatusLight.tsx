import { cn } from "@/lib/cn";
import { useT } from "@/lib/i18n";

const dotBase = "h-1.5 w-1.5 shrink-0 rounded-full";

// ConnectionLight 是连接节点左侧的状态灯：
// 已连接实心绿、连接中实心黄、失败实心红、未连接空心圈，
// 实心与空心的差别在侧边栏这种尺寸下比灰度差更好认。
export function ConnectionLight({
  status,
  readOnly,
}: {
  status?: string;
  readOnly: boolean;
}) {
  const t = useT();

  if (status === "ready") {
    return <span title={t("已连接")} className={cn(dotBase, "bg-ok")} />;
  }
  if (status === "loading") {
    return <span title={t("连接中")} className={cn(dotBase, "bg-warn")} />;
  }
  if (status === "error") {
    return <span title={t("连接失败")} className={cn(dotBase, "bg-danger")} />;
  }
  return (
    <span
      title={readOnly ? t("未连接（只读连接）") : t("未连接")}
      className={cn(dotBase, "border", readOnly ? "border-warn/70" : "border-faint")}
    />
  );
}

// SchemaLight 是库节点左侧的状态灯，与连接灯同一套形状语言：
// 已打开实心、未打开空心。
export function SchemaLight({ opened }: { opened: boolean }) {
  const t = useT();

  return (
    <span
      title={opened ? t("已打开") : t("未打开")}
      className={cn(dotBase, opened ? "bg-ok" : "border border-faint")}
    />
  );
}
