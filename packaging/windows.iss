#define AppVersion GetVersionNumbersString(Binary)
#define ReleaseVersion RemoveFileExt(AppVersion)

[Setup]
AppId=TunePort.Krusha24
AppName=TunePort
AppVersion={#ReleaseVersion}
AppPublisher=Krusha24
AppPublisherURL=https://github.com/Krusha24
VersionInfoVersion={#AppVersion}
VersionInfoProductVersion={#ReleaseVersion}
VersionInfoCopyright=© 2026 Krusha24
DefaultDirName={localappdata}\Programs\TunePort
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
DisableDirPage=yes
DisableProgramGroupPage=yes
WizardStyle=modern
SetupIconFile=..\desktop\icon.ico
UninstallDisplayIcon={app}\TunePort.exe
UninstallDisplayName=TunePort
OutputBaseFilename=TunePort-{#ReleaseVersion}-windows-x64-setup
Compression=lzma2
SolidCompression=yes
AppMutex=wails-app-77c39a71-7167-4b84-91b6-fc9bce1d5f58sim
CloseApplications=no
RestartApplications=no

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "ru"; MessagesFile: "compiler:Languages\Russian.isl"

[Tasks]
Name: desktopicon; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked

[Files]
Source: "{#Binary}"; DestDir: "{app}"
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\THIRD_PARTY_NOTICES.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\PRIVACY.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "START.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\TunePort"; Filename: "{app}\TunePort.exe"
Name: "{userdesktop}\TunePort"; Filename: "{app}\TunePort.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\TunePort.exe"; Description: "{cm:LaunchProgram,TunePort}"; Flags: postinstall nowait skipifsilent

[CustomMessages]
en.Newer=You already have a newer version of TunePort.
ru.Newer=У вас уже установлена более новая версия TunePort.

[Code]
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Installed, Current: Int64;
begin
  Result := '';
  if GetPackedVersion(ExpandConstant('{app}\TunePort.exe'), Installed) and
     StrToVersion('{#AppVersion}', Current) then
    if ComparePackedVersion(Installed, Current) > 0 then
      Result := CustomMessage('Newer');
end;
