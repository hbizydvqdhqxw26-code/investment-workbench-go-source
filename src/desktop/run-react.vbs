' Start the installed desktop program with the migrated local profile.
Option Explicit
Dim sh, fso, codeDir, binDir, exePath, projectDir, env
Set sh = CreateObject("WScript.Shell")
Set fso = CreateObject("Scripting.FileSystemObject")
codeDir = fso.GetParentFolderName(WScript.ScriptFullName)
projectDir = fso.GetParentFolderName(fso.GetParentFolderName(codeDir))
binDir = fso.BuildPath(projectDir, "output\desktop")
exePath = fso.BuildPath(binDir, "guanlan.exe")
If Not fso.FileExists(exePath) Then
  WScript.Echo "Installed Guanlan executable not found: " & exePath
  WScript.Quit 1
End If
Set env = sh.Environment("PROCESS")
env("GO_STOCK_INSTANCE") = "guanlan"
env("GO_STOCK_ROOT_DIR") = binDir
If Trim(env("TICKFLOW_API_KEY")) = "" Then env("TICKFLOW_API_KEY") = ReadProjectTickFlowKey()
If env("WB_SNAPSHOT_CONFIG") = "" Then
  env("WB_SNAPSHOT_CONFIG") = fso.BuildPath(binDir, "snapshot-link.json")
End If
sh.CurrentDirectory = binDir
sh.Run Chr(34) & exePath & Chr(34), 1, False

' Reuse the project's credential store if no explicit desktop key was provided.
Function ReadProjectTickFlowKey()
  Dim researchDir, interpreter, readerPath, reader, value
  ReadProjectTickFlowKey = ""
  researchDir = fso.BuildPath(projectDir, "src\research")
  interpreter = fso.BuildPath(researchDir, ".venv\Scripts\pythonw.exe")
  readerPath = fso.BuildPath(researchDir, "tools\api_keys.py")
  If Not fso.FileExists(interpreter) Or Not fso.FileExists(readerPath) Then Exit Function
  On Error Resume Next
  Set reader = sh.Exec(Chr(34) & interpreter & Chr(34) & " -B -X utf8 " & Chr(34) & readerPath & Chr(34) & " get tickflow")
  If Err.Number <> 0 Then Exit Function
  value = Trim(Replace(Replace(reader.StdOut.ReadAll, vbCr, ""), vbLf, ""))
  If Err.Number = 0 And reader.ExitCode = 0 Then ReadProjectTickFlowKey = value
End Function
