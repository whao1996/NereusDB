export interface AppError {
  code: string;
  message: string;
}

// 把 Go 侧返回的错误收敛成统一结构。
// Wails 会把 error.Error() 的文本带到前端，code 由驱动层的 Error 类型附加。
export function toAppError(error: unknown): AppError {
  if (typeof error === "string") {
    return { code: "", message: error };
  }
  if (error instanceof Error) {
    const code = (error as { code?: string }).code ?? "";
    return { code, message: error.message || "未知错误" };
  }
  return { code: "", message: "未知错误" };
}
