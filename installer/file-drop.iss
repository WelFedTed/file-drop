; The File Drop installer, which is what winget runs. Build it from the
; repository root after the release build, with Inno Setup 6:
;
;   go run ./tools/mksyso -ico builds/file-drop.ico
;   ISCC installer\file-drop.iss
;
; It packs builds\release\file-drop.exe, takes its version from that file's
; version resource (so it cannot disagree with the program it installs), and
; writes builds\release\file-drop-setup.exe.
;
; It installs for the current user only, into %LOCALAPPDATA%\Programs\File Drop.
; That is not a matter of taste: File Drop keeps its settings, its log and its
; self-updates beside its own .exe, so it needs a folder its user can write to,
; which Program Files is not. It also means no administrator prompt.

#define ExePath AddBackslash(SourcePath) + "..\builds\release\file-drop.exe"
#define AppVersion GetStringFileInfo(ExePath, "ProductVersion")
#if AppVersion == ""
  #error builds\release\file-drop.exe is missing or has no version - build it first
#endif

[Setup]
; AppId names the install in the registry, where the Installed Apps entry lives
; under "{AppId}_is1". It must never change: winget's manifests name it as the
; product code, and File Drop finds its own entry by it (see install_windows.go).
AppId={{98ED2B41-FE96-40A8-97FC-7789C373D5AF}
AppName=File Drop
AppVersion={#AppVersion}
AppPublisher=Bashful Buck
AppPublisherURL=https://github.com/WelFedTed/file-drop
AppSupportURL=https://github.com/WelFedTed/file-drop/issues
AppUpdatesURL=https://github.com/WelFedTed/file-drop/releases
AppCopyright=© 2026 Bashful Buck
VersionInfoVersion={#AppVersion}
VersionInfoCompany=Bashful Buck
VersionInfoDescription=File Drop installer
VersionInfoProductName=File Drop
VersionInfoProductVersion={#AppVersion}

PrivilegesRequired=lowest
DefaultDirName={autopf}\File Drop
DisableProgramGroupPage=yes
DisableDirPage=auto
DisableReadyPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
; winget does not exist before Windows 10, and Windows 7 and 8 have a build of
; their own, file-drop-win7.exe, which is not installed this way.
MinVersion=10.0

; Installed Apps shows the name without the version, which File Drop's own
; updates would otherwise leave out of date.
UninstallDisplayName=File Drop
UninstallDisplayIcon={app}\file-drop.exe
; Closing a running copy is done in [Code], for this install's copy only.
CloseApplications=no

SetupIconFile=..\builds\file-drop.ico
WizardStyle=modern
OutputDir=..\builds\release
OutputBaseFilename=file-drop-setup
Compression=lzma2/max
SolidCompression=yes

[Files]
Source: "..\builds\release\file-drop.exe"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\File Drop"; Filename: "{app}\file-drop.exe"; WorkingDir: "{app}"; Comment: "Receive files from your phone over the network"

[Run]
Filename: "{app}\file-drop.exe"; Description: "Start File Drop"; Flags: nowait postinstall skipifsilent

[UninstallDelete]
; Everything File Drop wrote beside itself: its settings, its log and what is
; left of its last self-update. The drop folder, wherever it is, is not here
; and is never touched.
Type: filesandordirs; Name: "{app}"

[Code]
// StopInstalledCopy ends any File Drop running from this install - the console
// copy, a hidden tray copy and a restarting one alike - so its .exe can be
// replaced or removed. A copy run from anywhere else is left alone.
procedure StopInstalledCopy();
var
  Exe, Cmd: String;
  Code: Integer;
begin
  Exe := ExpandConstant('{app}\file-drop.exe');
  if not FileExists(Exe) then
    Exit;
  // A single-quoted PowerShell string, so the only character to escape is the
  // quote itself, which a user name can contain.
  StringChangeEx(Exe, '''', '''''', True);
  Cmd := '-NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "' +
    'Get-Process -Name file-drop -ErrorAction SilentlyContinue | ' +
    'Where-Object Path -eq ''' + Exe + ''' | Stop-Process -Force; Start-Sleep -Milliseconds 500"';
  Exec('powershell.exe', Cmd, '', SW_HIDE, ewWaitUntilTerminated, Code);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopInstalledCopy();
  Result := '';
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    StopInstalledCopy();
end;
