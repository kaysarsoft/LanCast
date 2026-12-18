' ============================================================
'  屏幕共享（Windows）启动 / 停止脚本
'  文件名：screen-share.vbs
'
'  用法：
'    1. 双击：未运行时后台启动并打开观看页；正在运行时询问是否停止
'    2. 命令行：wscript screen-share.vbs start | stop | status
'
'  说明：
'    - 后台隐藏运行 screen-share-server.exe（默认端口 5678）
'    - 同目录下需要有 screen-share-server.exe
'    - 数据保存在同目录的 screen-share.db
' ============================================================
Option Explicit

Const PORT = 5678
Const EXE_NAME = "screen-share-server.exe"
Const VIEW_URL = "http://127.0.0.1:5678/"

Dim fso, shell, scriptDir, exePath, mode, pids

Set fso = CreateObject("Scripting.FileSystemObject")
Set shell = CreateObject("WScript.Shell")

scriptDir = fso.GetParentFolderName(WScript.ScriptFullName)
exePath = fso.BuildPath(scriptDir, EXE_NAME)

mode = ""
If WScript.Arguments.Count > 0 Then
  mode = LCase(Trim(WScript.Arguments(0)))
End If

pids = GetServerPids()

If mode = "" Then
  If pids <> "" Then
    If MsgBox("屏幕共享正在运行 (PID " & pids & ")。" & vbCrLf & "是否停止共享？", vbYesNo + vbQuestion, "屏幕共享") = vbYes Then
      Call StopServer(pids)
    End If
  Else
    Call StartServer()
  End If
ElseIf mode = "start" Then
  Call StartServer()
ElseIf mode = "stop" Then
  Call StopServer(pids)
ElseIf mode = "status" Then
  Call ShowStatus(pids)
Else
  MsgBox "用法: wscript screen-share.vbs [start|stop|status]", vbExclamation, "屏幕共享"
End If

' 查找本目录下正在运行的 screen-share-server.exe 进程，返回 PID（多个用逗号分隔）
Function GetServerPids()
  Dim wmi, procs, p, res, exe
  res = ""
  On Error Resume Next
  Set wmi = GetObject("winmgmts:\\.\root\cimv2")
  If Err.Number <> 0 Then
    Err.Clear
    GetServerPids = ""
    Exit Function
  End If
  Set procs = wmi.ExecQuery("SELECT ProcessId, ExecutablePath FROM Win32_Process WHERE Name='" & EXE_NAME & "'")
  For Each p In procs
    If Not IsNull(p.ExecutablePath) Then
      exe = p.ExecutablePath
      If LCase(exe) = LCase(exePath) Then
        If res <> "" Then res = res & ","
        res = res & p.ProcessId
      End If
    End If
  Next
  On Error GoTo 0
  GetServerPids = res
End Function

' 探测本地 HTTP 服务是否就绪
Function IsHttpReady()
  Dim http
  IsHttpReady = False
  On Error Resume Next
  Set http = CreateObject("WinHttp.WinHttpRequest.5.1")
  http.SetProxy 2
  http.SetTimeouts 1000, 1000, 1000, 2000
  http.Open "GET", "http://127.0.0.1:" & PORT & "/api/v1/info", False
  http.Send
  If Err.Number = 0 Then
    If http.Status = 200 Then IsHttpReady = True
  End If
  Err.Clear
  On Error GoTo 0
End Function

' 打开默认浏览器观看页
Sub OpenBrowser()
  On Error Resume Next
  shell.Run VIEW_URL, 1, False
  If Err.Number <> 0 Then
    Err.Clear
    CreateObject("Shell.Application").ShellExecute VIEW_URL
    Err.Clear
  End If
  On Error GoTo 0
End Sub

' 后台启动（隐藏窗口，不阻塞）
Sub StartServer()
  Dim i, ready
  If GetServerPids() <> "" Then
    MsgBox "屏幕共享已在运行 (PID " & GetServerPids() & ")，将直接打开观看页。", vbInformation, "屏幕共享"
    Call OpenBrowser()
    Exit Sub
  End If
  If Not fso.FileExists(exePath) Then
    MsgBox "未找到 " & EXE_NAME & "。" & vbCrLf & "请先运行 build.bat 编译，或把本脚本放到解压后的安装包目录中。", vbCritical, "屏幕共享"
    Exit Sub
  End If

  shell.CurrentDirectory = scriptDir
  On Error Resume Next
  shell.Run """" & exePath & """ --port " & PORT, 0, False
  If Err.Number <> 0 Then
    MsgBox "启动失败：" & Err.Description, vbCritical, "屏幕共享"
    Err.Clear
    Exit Sub
  End If
  On Error GoTo 0

  ready = False
  For i = 1 To 30
    WScript.Sleep 500
    If GetServerPids() <> "" Then
      If IsHttpReady() Then
        ready = True
        Exit For
      End If
    Else
      Exit For
    End If
  Next

  If ready Then
    Call OpenBrowser()
  Else
    If GetServerPids() <> "" Then
      MsgBox "屏幕共享已启动，但服务尚未就绪，请稍后手动打开：" & VIEW_URL, vbExclamation, "屏幕共享"
    Else
      MsgBox "启动失败：进程已退出。" & vbCrLf & "常见原因：端口 " & PORT & " 被占用。请检查后重试。", vbCritical, "屏幕共享"
    End If
  End If
End Sub

' 停止本目录下的 screen-share-server.exe
Sub StopServer(pids)
  Dim arr, i, pid, n
  If pids = "" Then
    MsgBox "屏幕共享当前未在运行。", vbInformation, "屏幕共享"
    Exit Sub
  End If
  arr = Split(pids, ",")
  For i = 0 To UBound(arr)
    pid = Trim(arr(i))
    If pid <> "" Then
      shell.Run "taskkill /F /PID " & pid, 0, True
    End If
  Next
  For n = 1 To 20
    If GetServerPids() = "" Then Exit For
    WScript.Sleep 250
  Next
  On Error Resume Next
  If GetServerPids() = "" Then
    If fso.FileExists(fso.BuildPath(scriptDir, "server.pid")) Then
      fso.DeleteFile fso.BuildPath(scriptDir, "server.pid"), True
    End If
  End If
  Err.Clear
  On Error GoTo 0
  If GetServerPids() = "" Then
    MsgBox "屏幕共享已停止 (PID " & pids & ")。", vbInformation, "屏幕共享"
  Else
    MsgBox "停止失败，请手动结束 " & EXE_NAME & " 进程（PID " & GetServerPids() & "）。", vbExclamation, "屏幕共享"
  End If
End Sub

Sub ShowStatus(pids)
  If pids <> "" Then
    MsgBox "屏幕共享正在运行 (PID " & pids & ")。" & vbCrLf & "观看地址：" & VIEW_URL, vbInformation, "屏幕共享"
  Else
    MsgBox "屏幕共享当前未在运行。", vbInformation, "屏幕共享"
  End If
End Sub
