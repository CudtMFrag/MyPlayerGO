; MyPlayerGO installer (Inno Setup 7). Built by scripts\build-installer.ps1, which
; passes AppVersion (0.1.0 or 0.2.0-beta.1), NumericVersion (0.1.0),
; PackageDir (the staged program folder) and OutputDir.
;
; Per-user: installs into %LOCALAPPDATA%\Programs\MyPlayerGO without UAC, so
; the app can update itself (the update helper runs this file with /SILENT
; /UPDATE /DIR=...). User data lives in %APPDATA%\MyPlayerGO, never here.

#ifndef AppVersion
  #error AppVersion is required
#endif
#ifndef NumericVersion
  #define NumericVersion AppVersion
#endif
#ifndef PackageDir
  #error PackageDir is required
#endif
#ifndef OutputDir
  #error OutputDir is required
#endif

; Wizard images (assets\brand\installer, made by a script): one per DPI step so
; Setup picks an exact fit. Small = header icon, large = Finished page side.
#define Img "..\..\assets\brand\installer\"
#define SmallImages(S) Img+"small"+S+"-58.png,"+Img+"small"+S+"-77.png,"+Img+"small"+S+"-97.png,"+Img+"small"+S+"-116.png,"+Img+"small"+S+"-124.png,"+Img+"small"+S+"-143.png,"+Img+"small"+S+"-159.png"
#define LargeImages(S) Img+"large"+S+"-202x386.png,"+Img+"large"+S+"-269x515.png,"+Img+"large"+S+"-336x643.png,"+Img+"large"+S+"-403x772.png,"+Img+"large"+S+"-430x824.png,"+Img+"large"+S+"-498x953.png,"+Img+"large"+S+"-534x1022.png"

[Setup]
; Never change AppId: installed copies are found and updated by it.
AppId={{C5EE5FB5-84B8-496B-96C0-D44F0DBD5F26}
AppName=MyPlayerGO
AppVersion={#AppVersion}
AppVerName=MyPlayerGO v{#AppVersion}
AppPublisher=WhiteBr1ck
AppPublisherURL=https://github.com/WhiteBr1ck/MyPlayerGO
AppSupportURL=https://github.com/WhiteBr1ck/MyPlayerGO/issues
AppUpdatesURL=https://github.com/WhiteBr1ck/MyPlayerGO/releases
AppCopyright=Copyright (C) 2026 WhiteBr1ck
DefaultDirName={localappdata}\Programs\MyPlayerGO
DefaultGroupName=MyPlayerGO
; Pages: options (tasks + install location, see [Code]), installing, finished.
DisableProgramGroupPage=yes
DisableWelcomePage=yes
DisableDirPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
UsePreviousAppDir=yes
UsePreviousTasks=yes
CloseApplications=yes
RestartApplications=no
ChangesAssociations=yes
SetupIconFile=..\..\assets\brand\MyPlayerGO.ico
WizardSmallImageFile={#SmallImages("")}
WizardSmallImageFileDynamicDark={#SmallImages("-dark")}
WizardImageFile={#LargeImages("")}
WizardImageFileDynamicDark={#LargeImages("-dark")}
UninstallDisplayIcon={app}\MyPlayerGO.exe
UninstallDisplayName=MyPlayerGO
OutputDir={#OutputDir}
OutputBaseFilename=MyPlayerGO-{#AppVersion}-windows-x64-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern dynamic windows11 hidebevels
ShowLanguageDialog=auto
VersionInfoVersion={#NumericVersion}
VersionInfoProductName=MyPlayerGO
VersionInfoProductVersion={#NumericVersion}
VersionInfoDescription=MyPlayerGO Setup

[Languages]
Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"

[Messages]
chinesesimplified.WizardSelectTasks=安装选项
chinesesimplified.SelectTasksDesc=选好后点击“安装”。
chinesesimplified.InstallingLabel=请稍候。
chinesesimplified.FinishedHeadingLabel=安装完成
english.WizardSelectTasks=Install options
english.SelectTasksDesc=Choose your options, then click Install.
english.InstallingLabel=Please wait.
english.FinishedHeadingLabel=Setup complete

[CustomMessages]
chinesesimplified.AssocGroup=文件关联：
chinesesimplified.AssocVideo=用 MyPlayerGO 打开视频文件
chinesesimplified.AssocAudio=用 MyPlayerGO 打开音频文件
chinesesimplified.AdditionalIcons=快捷方式：
chinesesimplified.DirGroup=安装位置：
chinesesimplified.DirChange=更改(&C)…
chinesesimplified.DirBrowse=选择安装位置（会在其中建立 MyPlayerGO 文件夹）
chinesesimplified.FinishedText=可以从开始菜单打开 MyPlayerGO。
chinesesimplified.DeleteData=是否同时删除 MyPlayerGO 的用户数据？%n%n包括设置、播放记录、媒体服务器、刮削的资料和缓存。删除后无法恢复。
english.AssocGroup=File associations:
english.AssocVideo=Open video files with MyPlayerGO
english.AssocAudio=Open audio files with MyPlayerGO
english.AdditionalIcons=Shortcuts:
english.DirGroup=Install location:
english.DirChange=&Change…
english.DirBrowse=Choose where to install (a MyPlayerGO folder is made inside it)
english.FinishedText=You can open MyPlayerGO from the Start menu.
english.DeleteData=Also delete your MyPlayerGO data?%n%nThis includes settings, history, media servers, scraped metadata and caches. It can't be undone.

[Tasks]
Name: "assocvideo"; Description: "{cm:AssocVideo}"; GroupDescription: "{cm:AssocGroup}"
Name: "assocaudio"; Description: "{cm:AssocAudio}"; GroupDescription: "{cm:AssocGroup}"
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#PackageDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs

[Icons]
Name: "{group}\MyPlayerGO"; Filename: "{app}\MyPlayerGO.exe"; WorkingDir: "{app}"
Name: "{autodesktop}\MyPlayerGO"; Filename: "{app}\MyPlayerGO.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Run]
; Associations go through the app's own code (internal/winx/assoc_windows.go):
; the same keys the 文件关联 setting writes. An update keeps what the user
; set since, so it skips this; so does an install with both boxes cleared
; (another copy may own the associations).
Filename: "{app}\MyPlayerGO.exe"; Parameters: "--register-assoc={code:AssocKinds}"; Flags: runhidden waituntilterminated; Check: WantsAssoc
Filename: "{app}\MyPlayerGO.exe"; Description: "{cm:LaunchProgram,MyPlayerGO}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Close what runs from this folder (the app, its players, their mpv), then
; remove the associations.
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -NonInteractive -Command ""Get-Process MyPlayerGO,mpv -ErrorAction SilentlyContinue | Where-Object {{ $_.Path -like '{app}\*' } | Stop-Process -Force"""; Flags: runhidden waituntilterminated; RunOnceId: "CloseApp"
Filename: "{app}\MyPlayerGO.exe"; Parameters: "--unregister-assoc"; Flags: runhidden waituntilterminated; RunOnceId: "UnregisterAssoc"

[UninstallDelete]
; Files the app writes into its own folder (shaders, scripts) and the
; downloaded updates; user data is asked about below.
Type: filesandordirs; Name: "{app}\runtime"
Type: filesandordirs; Name: "{localappdata}\MyPlayerGO\updates"

[Code]
var
  DirGroupLabel, DirPathLabel: TNewStaticText;
  DirButton: TNewButton;

function IsUpdate: Boolean;
begin
  Result := Pos('/UPDATE', UpperCase(GetCmdTail)) > 0;
end;

{ The tasks page is the only options page: the tasks, then the install location
  (WizardForm.DirEdit, which the folder page would edit) with a button to change it. }
procedure ShowDir;
begin
  DirPathLabel.Caption := MinimizePathName(WizardForm.DirEdit.Text, DirPathLabel.Font, DirPathLabel.Width);
end;

procedure DirButtonClick(Sender: TObject);
var
  Dir: String;
begin
  Dir := ExtractFileDir(RemoveBackslashUnlessRoot(WizardForm.DirEdit.Text));
  if not BrowseForFolder(CustomMessage('DirBrowse'), Dir, True) then
    exit;
  { As on Inno's own folder page: install into a MyPlayerGO folder inside the pick. }
  if CompareText(ExtractFileName(RemoveBackslashUnlessRoot(Dir)), 'MyPlayerGO') <> 0 then
    Dir := AddBackslash(Dir) + 'MyPlayerGO';
  WizardForm.DirEdit.Text := Dir;
  ShowDir;
end;

procedure InitializeWizard;
var
  Page: TNewNotebookPage;
  X: Integer;
begin
  { One left edge for the page heading, its description and the page content,
    whose right edge lines up with the Cancel button. }
  X := WizardForm.PageNameLabel.Left;
  WizardForm.PageDescriptionLabel.Width := WizardForm.PageDescriptionLabel.Width + WizardForm.PageDescriptionLabel.Left - X;
  WizardForm.PageDescriptionLabel.Left := X;
  WizardForm.InnerNotebook.Width := WizardForm.CancelButton.Left + WizardForm.CancelButton.Width - X;
  WizardForm.InnerNotebook.Left := X;

  Page := WizardForm.SelectTasksPage;
  DirGroupLabel := TNewStaticText.Create(Page);
  DirGroupLabel.Parent := Page;
  DirGroupLabel.Caption := CustomMessage('DirGroup');
  DirPathLabel := TNewStaticText.Create(Page);
  DirPathLabel.Parent := Page;
  DirPathLabel.AutoSize := False;
  DirPathLabel.ShowAccelChar := False;
  DirButton := TNewButton.Create(Page);
  DirButton.Parent := Page;
  DirButton.Caption := CustomMessage('DirChange');
  DirButton.OnClick := @DirButtonClick;
end;

{ Laid out when shown: the task list is filled only then. The location takes
  the next two rows as if it were one more group of the list: its caption, then
  the folder where the items' text starts, the button on the right edge. }
procedure LayoutTasksPage;
var
  List: TNewCheckListBox;
  Row, Y: Integer;
begin
  List := WizardForm.TasksList;
  { A bit above the natural row height, so every row is exactly this tall. }
  Row := ScaleY(24);
  List.MinItemHeight := Row;
  List.Top := WizardForm.SelectTasksLabel.Top;
  List.Height := List.Items.Count * Row + ScaleY(4);
  WizardForm.SelectTasksLabel.Visible := False;
  Y := List.Top + List.Items.Count * Row;
  DirGroupLabel.Left := List.Left;
  DirGroupLabel.Top := Y + (Row - DirGroupLabel.Height) div 2;
  Y := Y + Row + Row div 2;
  DirButton.Width := WizardForm.CancelButton.Width;
  DirButton.Height := WizardForm.CancelButton.Height;
  DirButton.Left := List.Left + List.Width - DirButton.Width;
  DirButton.Top := Y - DirButton.Height div 2;
  DirPathLabel.Left := List.Left + ScaleX(18);
  DirPathLabel.Width := DirButton.Left - ScaleX(12) - DirPathLabel.Left;
  DirPathLabel.Height := DirGroupLabel.Height;
  DirPathLabel.Top := Y - DirPathLabel.Height div 2;
  ShowDir;
end;

{ One line instead of "installed" (the heading says so) plus "click Finish";
  the run checkbox follows it, its bottom kept. Finish takes the place of the
  hidden Cancel button. }
procedure LayoutFinishedPage;
var
  Bottom: Integer;
begin
  WizardForm.NextButton.Left := WizardForm.CancelButton.Left;
  WizardForm.FinishedLabel.Caption := CustomMessage('FinishedText') + #13#10;
  WizardForm.FinishedLabel.AdjustHeight;
  Bottom := WizardForm.RunList.Top + WizardForm.RunList.Height;
  WizardForm.RunList.Top := WizardForm.FinishedLabel.Top + WizardForm.FinishedLabel.Height;
  WizardForm.RunList.Height := Bottom - WizardForm.RunList.Top;
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  if CurPageID = wpSelectTasks then
  begin
    LayoutTasksPage;
    { It is the last page before installing (no ready page). }
    WizardForm.NextButton.Caption := SetupMessage(msgButtonInstall);
  end
  else if CurPageID = wpFinished then
    LayoutFinishedPage;
end;

function WantsAssoc: Boolean;
begin
  Result := (not IsUpdate) and (WizardIsTaskSelected('assocvideo') or WizardIsTaskSelected('assocaudio'));
end;

function AssocKinds(Param: String): String;
begin
  Result := '';
  if WizardIsTaskSelected('assocvideo') then
    Result := 'video';
  if WizardIsTaskSelected('assocaudio') then
  begin
    if Result <> '' then
      Result := Result + ',';
    Result := Result + 'audio';
  end;
end;

{ The data folder chosen in 关于 (datadir.txt, UTF-8, in %APPDATA%\MyPlayerGO). }
function ChosenDataDir(Home: String): String;
var
  Lines: TArrayOfString;
begin
  Result := '';
  if LoadStringsFromFile(AddBackslash(Home) + 'datadir.txt', Lines) and (GetArrayLength(Lines) > 0) then
    Result := Trim(Lines[0]);
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Home, Chosen: String;
begin
  if (CurUninstallStep <> usPostUninstall) or UninstallSilent then
    exit;
  if MsgBox(CustomMessage('DeleteData'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) <> IDYES then
    exit;
  Home := ExpandConstant('{userappdata}\MyPlayerGO');
  Chosen := ChosenDataDir(Home);
  { Only a folder that really holds MyPlayerGO's data. }
  if (Chosen <> '') and DirExists(Chosen) and FileExists(AddBackslash(Chosen) + 'state.json') then
    DelTree(Chosen, True, True, True);
  DelTree(Home, True, True, True);
  DelTree(ExpandConstant('{localappdata}\MyPlayerGO'), True, True, True);
end;
