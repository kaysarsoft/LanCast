Dim ws
Set ws = WScript.CreateObject("WScript.Shell")
ws.run "taskkill /f /im screen-share-server.exe", 0
WScript.quit
