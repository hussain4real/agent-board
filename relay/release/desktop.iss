[Setup]
AppId=AgentBoardDesktop
AppName=Agent Board
AppVersion={#Version}
ArchitecturesAllowed={#Cpu}
DefaultDirName={localappdata}\Programs\Agent Board
PrivilegesRequired=lowest
OutputBaseFilename={#Output}
CloseApplications=no
Compression=lzma2
SolidCompression=yes

[Files]
Source: "{#Source}\agent-board-desktop.exe"; DestDir: "{app}\{#Version}"
[Icons]
Name: "{userprograms}\Agent Board"; Filename: "{app}\{#Version}\agent-board-desktop.exe"
[Run]
Filename: "{app}\{#Version}\agent-board-desktop.exe"; Flags: postinstall nowait skipifsilent; Description: "Open Agent Board"
