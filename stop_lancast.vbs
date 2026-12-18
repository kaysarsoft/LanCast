Dim ws
Set ws = WScript.CreateObject("WScript.Shell")
ws.run "taskkill /f /im lancast-server.exe", 0
WScript.quit
