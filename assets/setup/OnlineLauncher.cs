using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Drawing;
using System.Globalization;
using System.IO;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Windows.Forms;

namespace MaaSilverPalace.Bootstrap
{
    internal static class Program
    {
        [DllImport("user32.dll")]
        private static extern bool SetProcessDPIAware();

        [STAThread]
        private static int Main(string[] args)
        {
            bool checkOnly = false;
            bool repair = false;
            bool noMirror = false;
            bool noLaunch = false;
            List<string> passthrough = new List<string>();

            for (int i = 0; i < args.Length; i++)
            {
                string arg = args[i];
                string lower = arg.ToLowerInvariant();
                if (lower == "--check" || lower == "-check")
                {
                    checkOnly = true;
                }
                else if (lower == "--repair" || lower == "-repair")
                {
                    repair = true;
                }
                else if (lower == "--no-mirror" || lower == "-nomirror")
                {
                    noMirror = true;
                }
                else if (lower == "--no-launch" || lower == "-nolaunch")
                {
                    noLaunch = true;
                }
                else
                {
                    passthrough.Add(arg);
                }
            }

            string rootDir = AppDomain.CurrentDomain.BaseDirectory.TrimEnd(Path.DirectorySeparatorChar, Path.AltDirectorySeparatorChar);
            string appDir = Path.Combine(rootDir, "app");
            List<string> missing;
            bool ready = CheckRuntimeReady(appDir, out missing);

            if (checkOnly)
            {
                try
                {
                    if (ready)
                    {
                        Console.WriteLine("ready");
                    }
                    else
                    {
                        Console.WriteLine("missing: " + string.Join(", ", missing.ToArray()));
                    }
                }
                catch
                {
                }
                return ready ? 0 : 3;
            }

            if (ready && !repair)
            {
                return LaunchMainApp(appDir, passthrough) ? 0 : 1;
            }

            try
            {
                SetProcessDPIAware();
            }
            catch
            {
            }

            Application.EnableVisualStyles();
            Application.SetCompatibleTextRenderingDefault(false);

            using (SetupForm form = new SetupForm(rootDir, appDir, repair, noMirror, noLaunch, passthrough))
            {
                Application.Run(form);
                return form.ExitCodeResult;
            }
        }

        internal static bool CheckRuntimeReady(string appDir, out List<string> missing)
        {
            missing = new List<string>();
            string exePath = Path.Combine(appDir, "MaaSilverPalace.exe");
            string pyPath = Path.Combine(appDir, ".venv", "Scripts", "python.exe");
            string dllPath = Path.Combine(appDir, "maafw", "MaaFramework.dll");
            string detPath = Path.Combine(appDir, "resource", "base", "model", "ocr", "det.onnx");
            string recPath = Path.Combine(appDir, "resource", "base", "model", "ocr", "rec.onnx");
            string markerPath = Path.Combine(appDir, "setup", ".runtime_ready");

            if (!File.Exists(exePath)) missing.Add("app\\MaaSilverPalace.exe");
            if (!File.Exists(pyPath)) missing.Add("app\\.venv\\Scripts\\python.exe");
            if (!File.Exists(dllPath)) missing.Add("app\\maafw\\MaaFramework.dll");
            if (!FileExistsMinSize(detPath, 1000000)) missing.Add("app\\resource\\base\\model\\ocr\\det.onnx");
            if (!FileExistsMinSize(recPath, 1000000)) missing.Add("app\\resource\\base\\model\\ocr\\rec.onnx");
            if (!File.Exists(markerPath))
            {
                missing.Add("app\\setup\\.runtime_ready");
            }
            else
            {
                string buildInfoPath = Path.Combine(appDir, "BUILD_INFO.json");
                if (File.Exists(buildInfoPath))
                {
                    try
                    {
                        string expectedVer = ExtractJsonString(File.ReadAllText(buildInfoPath, Encoding.UTF8), "version");
                        string readyVer = ExtractJsonString(File.ReadAllText(markerPath, Encoding.UTF8), "version");
                        if (!string.IsNullOrEmpty(expectedVer) && expectedVer != readyVer)
                        {
                            missing.Add("runtime-version-mismatch");
                        }
                    }
                    catch
                    {
                        missing.Add("runtime-version-mismatch");
                    }
                }
            }

            string pyvenvCfg = Path.Combine(appDir, ".venv", "pyvenv.cfg");
            if (File.Exists(pyvenvCfg))
            {
                try
                {
                    string[] cfgLines = File.ReadAllLines(pyvenvCfg, Encoding.UTF8);
                    for (int i = 0; i < cfgLines.Length; i++)
                    {
                        string line = cfgLines[i].Trim();
                        if (line.StartsWith("home", StringComparison.OrdinalIgnoreCase))
                        {
                            int eq = line.IndexOf('=');
                            if (eq > 0 && line.Substring(0, eq).Trim().Equals("home", StringComparison.OrdinalIgnoreCase))
                            {
                                string homeDir = line.Substring(eq + 1).Trim();
                                if (!string.IsNullOrEmpty(homeDir) && !Directory.Exists(homeDir))
                                {
                                    missing.Add("python-home-missing");
                                }
                                break;
                            }
                        }
                    }
                }
                catch
                {
                }
            }

            return missing.Count == 0;
        }

        private static string ExtractJsonString(string json, string key)
        {
            if (string.IsNullOrEmpty(json) || string.IsNullOrEmpty(key)) return "";
            string token = "\"" + key + "\"";
            int keyIdx = json.IndexOf(token, StringComparison.Ordinal);
            if (keyIdx < 0) return "";
            int colonIdx = json.IndexOf(':', keyIdx + token.Length);
            if (colonIdx < 0) return "";
            int startQuote = json.IndexOf('"', colonIdx + 1);
            if (startQuote < 0) return "";
            int endQuote = json.IndexOf('"', startQuote + 1);
            if (endQuote < 0) return "";
            return json.Substring(startQuote + 1, endQuote - startQuote - 1);
        }

        private static bool FileExistsMinSize(string path, long minBytes)
        {
            try
            {
                FileInfo info = new FileInfo(path);
                return info.Exists && info.Length > minBytes;
            }
            catch
            {
                return false;
            }
        }

        internal static bool LaunchMainApp(string appDir, List<string> passthrough)
        {
            string exePath = Path.Combine(appDir, "MaaSilverPalace.exe");
            if (!File.Exists(exePath))
            {
                bool isZh = CultureInfo.CurrentUICulture.Name.StartsWith("zh", StringComparison.OrdinalIgnoreCase);
                string msg = isZh
                    ? "未找到主程序：\n" + exePath
                    : "Main executable not found:\n" + exePath;
                MessageBox.Show(msg, "MaaSilverPalace", MessageBoxButtons.OK, MessageBoxIcon.Error);
                return false;
            }

            ProcessStartInfo psi = new ProcessStartInfo();
            psi.FileName = exePath;
            psi.WorkingDirectory = appDir;
            psi.UseShellExecute = true;
            if (passthrough != null && passthrough.Count > 0)
            {
                psi.Arguments = JoinArgs(passthrough);
            }
            Process.Start(psi);
            return true;
        }

        internal static string JoinArgs(List<string> args)
        {
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < args.Count; i++)
            {
                if (i > 0) sb.Append(' ');
                string s = args[i];
                if (s.IndexOfAny(new char[] { ' ', '\t', '"' }) >= 0)
                {
                    sb.Append('"').Append(s.Replace("\"", "\\\"")).Append('"');
                }
                else
                {
                    sb.Append(s);
                }
            }
            return sb.ToString();
        }
    }

    internal sealed class SetupForm : Form
    {
        private const string ReleasesUrl = "https://github.com/ArsvineZhu/MaaSilverPalace/releases/latest";

        [DllImport("user32.dll")]
        private static extern IntPtr GetDC(IntPtr hWnd);

        [DllImport("user32.dll")]
        private static extern int ReleaseDC(IntPtr hWnd, IntPtr hDC);

        [DllImport("gdi32.dll")]
        private static extern int GetDeviceCaps(IntPtr hdc, int nIndex);

        private static float GetSystemDpiScale()
        {
            IntPtr hdc = IntPtr.Zero;
            try
            {
                hdc = GetDC(IntPtr.Zero);
                if (hdc != IntPtr.Zero)
                {
                    int dpiX = GetDeviceCaps(hdc, 88);
                    if (dpiX > 0)
                    {
                        return Math.Max(1.0f, dpiX / 96.0f);
                    }
                }
            }
            catch
            {
            }
            finally
            {
                if (hdc != IntPtr.Zero)
                {
                    ReleaseDC(IntPtr.Zero, hdc);
                }
            }
            return 1.0f;
        }

        private readonly string _rootDir;
        private readonly string _appDir;
        private readonly bool _repair;
        private readonly bool _noLaunch;
        private readonly List<string> _passthrough;
        private readonly bool _isZh;
        private readonly bool _hasNonAsciiPath;
        private readonly float _scale;

        private readonly Label _titleLabel;
        private readonly Label _subtitleLabel;
        private readonly Label[] _stepIcons;
        private readonly Label[] _stepLabels;
        private readonly ProgressBar _progressBar;
        private readonly Label _statusLabel;
        private readonly Button _toggleLogBtn;
        private readonly TextBox _logBox;
        private readonly Label _footerHintLabel;
        private readonly Button _cancelBtn;
        private readonly Button _retryBtn;
        private readonly Button _noMirrorBtn;
        private readonly Button _offlineBtn;
        private readonly Button _copyLogBtn;

        private readonly StringBuilder _logBuffer;
        private readonly int _collapsedHeight;
        private readonly int _expandedHeight;
        private readonly int _baseYAfterSteps;

        private Process _proc;
        private volatile bool _cancelled;
        private volatile bool _running;
        private bool _logExpanded;
        private bool _currentNoMirror;
        private int _activeStep = -1;
        private int _exitCodeResult = 1;

        public int ExitCodeResult
        {
            get { return _exitCodeResult; }
        }

        public SetupForm(string rootDir, string appDir, bool repair, bool noMirror, bool noLaunch, List<string> passthrough)
        {
            _rootDir = rootDir;
            _appDir = appDir;
            _repair = repair;
            _currentNoMirror = noMirror;
            _noLaunch = noLaunch;
            _passthrough = passthrough ?? new List<string>();
            _isZh = CultureInfo.CurrentUICulture.Name.StartsWith("zh", StringComparison.OrdinalIgnoreCase);
            _hasNonAsciiPath = ContainsNonAscii(rootDir);
            _logBuffer = new StringBuilder();

            _scale = GetSystemDpiScale();

            string fontName = _isZh ? "Microsoft YaHei UI" : "Segoe UI";
            Color bg = Color.FromArgb(248, 249, 251);
            Color ink = Color.FromArgb(24, 28, 36);
            Color muted = Color.FromArgb(92, 102, 118);

            SuspendLayout();
            AutoScaleMode = AutoScaleMode.None;
            Text = _isZh ? "MaaSilverPalace 运行环境初始化" : "MaaSilverPalace Runtime Setup";
            StartPosition = FormStartPosition.CenterScreen;
            FormBorderStyle = FormBorderStyle.FixedDialog;
            MaximizeBox = false;
            BackColor = bg;
            ForeColor = ink;
            Font = new Font(fontName, 9.25f, FontStyle.Regular, GraphicsUnit.Point);

            Icon exeIcon = null;
            try
            {
                exeIcon = Icon.ExtractAssociatedIcon(Application.ExecutablePath);
                if (exeIcon != null)
                {
                    Icon = exeIcon;
                }
            }
            catch
            {
            }

            int formWidth = S(560);
            int pad = S(24);
            int contentW = formWidth - pad * 2;
            int y = S(22);

            PictureBox logoBox = new PictureBox();
            logoBox.Location = new Point(pad, y + S(2));
            logoBox.Size = new Size(S(40), S(40));
            logoBox.SizeMode = PictureBoxSizeMode.Zoom;
            if (exeIcon != null)
            {
                try
                {
                    logoBox.Image = exeIcon.ToBitmap();
                }
                catch
                {
                }
            }
            Controls.Add(logoBox);

            _titleLabel = new Label();
            _titleLabel.Text = _isZh ? "MaaSilverPalace 首次启动环境初始化" : "MaaSilverPalace Runtime Setup";
            _titleLabel.Font = new Font(fontName, 13.5f, FontStyle.Bold, GraphicsUnit.Point);
            _titleLabel.ForeColor = ink;
            _titleLabel.Location = new Point(pad + S(52), y - S(1));
            _titleLabel.Size = new Size(contentW - S(52), S(30));
            Controls.Add(_titleLabel);

            _subtitleLabel = new Label();
            _subtitleLabel.Text = _isZh
                ? "自动下载并校验运行环境，完成后自动启动主程序"
                : "Automatically downloading and verifying runtime components";
            _subtitleLabel.Font = new Font(fontName, 9.0f, FontStyle.Regular, GraphicsUnit.Point);
            _subtitleLabel.ForeColor = muted;
            _subtitleLabel.Location = new Point(pad + S(52), y + S(29));
            _subtitleLabel.Size = new Size(contentW - S(52), S(22));
            Controls.Add(_subtitleLabel);

            y += S(62);

            if (_hasNonAsciiPath)
            {
                Panel warnPanel = new Panel();
                warnPanel.Location = new Point(pad, y);
                warnPanel.Size = new Size(contentW, S(50));
                warnPanel.BackColor = Color.FromArgb(255, 246, 224);

                Panel warnAccent = new Panel();
                warnAccent.Location = new Point(0, 0);
                warnAccent.Size = new Size(S(4), S(50));
                warnAccent.BackColor = Color.FromArgb(217, 140, 26);
                warnPanel.Controls.Add(warnAccent);

                Label warnLabel = new Label();
                warnLabel.Text = _isZh
                    ? "提示：当前目录包含中文或非 ASCII 字符。如遇 OCR/运行异常，建议移至简短英文路径（如 D:\\MaaSilverPalace）。"
                    : "Note: This folder contains non-ASCII characters. If OCR or launch fails, move it to a short ASCII path (e.g. D:\\MaaSilverPalace).";
                warnLabel.Font = new Font(fontName, 8.5f, FontStyle.Regular, GraphicsUnit.Point);
                warnLabel.ForeColor = Color.FromArgb(120, 74, 12);
                warnLabel.Location = new Point(S(14), S(6));
                warnLabel.Size = new Size(contentW - S(22), S(38));
                warnPanel.Controls.Add(warnLabel);

                Controls.Add(warnPanel);
                y += S(62);
            }

            string[] names = _isZh
                ? new string[]
                {
                    "安装独立 Python 3.14 运行时",
                    "安装锁定依赖包（国内镜像优先）",
                    "同步 MaaFramework 6.0 核心组件",
                    "下载并校验 PaddleOCR 识别模型",
                    "运行环境自检并启动主程序"
                }
                : new string[]
                {
                    "Install isolated Python 3.14 runtime",
                    "Install hash-locked Python dependencies",
                    "Sync MaaFramework 6.0 native binaries",
                    "Download and verify PaddleOCR models",
                    "Run runtime self-check and launch GUI"
                };

            Panel card = new Panel();
            card.Location = new Point(pad, y);
            card.Size = new Size(contentW, S(170));
            card.BackColor = Color.White;
            card.BorderStyle = BorderStyle.FixedSingle;

            _stepIcons = new Label[5];
            _stepLabels = new Label[5];
            for (int i = 0; i < 5; i++)
            {
                int rowY = S(12) + i * S(30);
                Label iconLbl = new Label();
                iconLbl.Text = "○";
                iconLbl.TextAlign = ContentAlignment.MiddleCenter;
                iconLbl.Font = new Font(fontName, 10.0f, FontStyle.Bold, GraphicsUnit.Point);
                iconLbl.ForeColor = Color.FromArgb(170, 178, 192);
                iconLbl.Location = new Point(S(12), rowY);
                iconLbl.Size = new Size(S(24), S(24));
                card.Controls.Add(iconLbl);

                Label textLbl = new Label();
                textLbl.Text = names[i];
                textLbl.TextAlign = ContentAlignment.MiddleLeft;
                textLbl.Font = new Font(fontName, 9.25f, FontStyle.Regular, GraphicsUnit.Point);
                textLbl.ForeColor = Color.FromArgb(110, 118, 132);
                textLbl.Location = new Point(S(40), rowY);
                textLbl.Size = new Size(contentW - S(56), S(24));
                card.Controls.Add(textLbl);

                _stepIcons[i] = iconLbl;
                _stepLabels[i] = textLbl;
            }
            Controls.Add(card);
            y += S(184);

            _progressBar = new ProgressBar();
            _progressBar.Location = new Point(pad, y);
            _progressBar.Size = new Size(contentW, S(18));
            _progressBar.Minimum = 0;
            _progressBar.Maximum = 100;
            _progressBar.Value = 2;
            _progressBar.Style = ProgressBarStyle.Continuous;
            Controls.Add(_progressBar);
            y += S(26);

            _statusLabel = new Label();
            _statusLabel.Text = _isZh ? "正在准备环境初始化脚本..." : "Preparing bootstrap script...";
            _statusLabel.ForeColor = muted;
            _statusLabel.Font = new Font(fontName, 8.75f, FontStyle.Regular, GraphicsUnit.Point);
            _statusLabel.Location = new Point(pad, y);
            _statusLabel.Size = new Size(contentW - S(118), S(22));
            _statusLabel.AutoEllipsis = true;
            Controls.Add(_statusLabel);

            _toggleLogBtn = new Button();
            _toggleLogBtn.Text = _isZh ? "查看详细日志" : "Show log";
            _toggleLogBtn.Location = new Point(pad + contentW - S(110), y - S(3));
            _toggleLogBtn.Size = new Size(S(110), S(26));
            _toggleLogBtn.FlatStyle = FlatStyle.System;
            _toggleLogBtn.Click += OnToggleLogClick;
            Controls.Add(_toggleLogBtn);
            y += S(32);

            _baseYAfterSteps = y;

            _logBox = new TextBox();
            _logBox.Multiline = true;
            _logBox.ReadOnly = true;
            _logBox.ScrollBars = ScrollBars.Vertical;
            _logBox.WordWrap = false;
            _logBox.BackColor = Color.FromArgb(22, 26, 34);
            _logBox.ForeColor = Color.FromArgb(226, 232, 240);
            _logBox.Font = new Font("Consolas", 8.5f, FontStyle.Regular, GraphicsUnit.Point);
            _logBox.Location = new Point(pad, _baseYAfterSteps);
            _logBox.Size = new Size(contentW, S(148));
            _logBox.Visible = false;
            Controls.Add(_logBox);

            _footerHintLabel = new Label();
            _footerHintLabel.Text = _isZh
                ? "首次约需 1–2 分钟，完成后下次直接启动"
                : "First run takes ~1–2 min; subsequent launches start instantly";
            _footerHintLabel.ForeColor = muted;
            _footerHintLabel.Font = new Font(fontName, 8.5f, FontStyle.Regular, GraphicsUnit.Point);
            _footerHintLabel.TextAlign = ContentAlignment.MiddleLeft;
            _footerHintLabel.Size = new Size(contentW - S(96), S(28));
            Controls.Add(_footerHintLabel);

            _cancelBtn = new Button();
            _cancelBtn.Text = _isZh ? "取消" : "Cancel";
            _cancelBtn.Size = new Size(S(88), S(30));
            _cancelBtn.FlatStyle = FlatStyle.System;
            _cancelBtn.Click += OnCancelClick;
            Controls.Add(_cancelBtn);

            _retryBtn = new Button();
            _retryBtn.Text = _isZh ? "重试" : "Retry";
            _retryBtn.Size = new Size(S(78), S(30));
            _retryBtn.FlatStyle = FlatStyle.System;
            _retryBtn.Visible = false;
            _retryBtn.Click += OnRetryClick;
            Controls.Add(_retryBtn);

            _noMirrorBtn = new Button();
            _noMirrorBtn.Text = _isZh ? "直连官方重试" : "Retry Direct";
            _noMirrorBtn.Size = new Size(S(112), S(30));
            _noMirrorBtn.FlatStyle = FlatStyle.System;
            _noMirrorBtn.Visible = false;
            _noMirrorBtn.Click += OnNoMirrorRetryClick;
            Controls.Add(_noMirrorBtn);

            _offlineBtn = new Button();
            _offlineBtn.Text = _isZh ? "下载离线完整包" : "Offline Full Pack";
            _offlineBtn.Size = new Size(S(126), S(30));
            _offlineBtn.FlatStyle = FlatStyle.System;
            _offlineBtn.Visible = false;
            _offlineBtn.Click += OnOfflineClick;
            Controls.Add(_offlineBtn);

            _copyLogBtn = new Button();
            _copyLogBtn.Text = _isZh ? "复制日志" : "Copy Log";
            _copyLogBtn.Size = new Size(S(92), S(30));
            _copyLogBtn.FlatStyle = FlatStyle.System;
            _copyLogBtn.Visible = false;
            _copyLogBtn.Click += OnCopyLogClick;
            Controls.Add(_copyLogBtn);

            _collapsedHeight = _baseYAfterSteps + S(56);
            _expandedHeight = _baseYAfterSteps + S(160) + S(56);

            ClientSize = new Size(formWidth, _collapsedHeight);
            LayoutFooter(pad, contentW);
            ResumeLayout(false);

            Shown += OnFormShown;
            FormClosing += OnFormClosing;
        }

        private int S(int v)
        {
            return (int)Math.Round(v * _scale);
        }

        private static bool ContainsNonAscii(string value)
        {
            if (string.IsNullOrEmpty(value)) return false;
            for (int i = 0; i < value.Length; i++)
            {
                if (value[i] > 127) return true;
            }
            return false;
        }

        private void LayoutFooter(int pad, int contentW)
        {
            int footerY = _logExpanded ? (_baseYAfterSteps + S(160) + S(10)) : (_baseYAfterSteps + S(10));
            _footerHintLabel.Location = new Point(pad, footerY + S(1));
            _cancelBtn.Location = new Point(pad + contentW - _cancelBtn.Width, footerY);

            int rightX = pad + contentW;
            _copyLogBtn.Location = new Point(rightX - _copyLogBtn.Width, footerY);
            rightX -= _copyLogBtn.Width + S(8);
            _offlineBtn.Location = new Point(rightX - _offlineBtn.Width, footerY);
            rightX -= _offlineBtn.Width + S(8);
            _noMirrorBtn.Location = new Point(rightX - _noMirrorBtn.Width, footerY);
            rightX -= _noMirrorBtn.Width + S(8);
            _retryBtn.Location = new Point(rightX - _retryBtn.Width, footerY);
        }

        private void SetLogExpanded(bool expanded)
        {
            _logExpanded = expanded;
            _logBox.Visible = expanded;
            _toggleLogBtn.Text = expanded
                ? (_isZh ? "收起日志" : "Hide log")
                : (_isZh ? "查看详细日志" : "Show log");
            int pad = S(24);
            int contentW = ClientSize.Width - pad * 2;
            ClientSize = new Size(ClientSize.Width, expanded ? _expandedHeight : _collapsedHeight);
            LayoutFooter(pad, contentW);
        }

        private void SetButtonsMode(bool failed)
        {
            _footerHintLabel.Visible = !failed;
            _cancelBtn.Visible = !failed;
            _retryBtn.Visible = failed;
            _noMirrorBtn.Visible = failed;
            _offlineBtn.Visible = failed;
            _copyLogBtn.Visible = failed;
        }

        private void ResetStepsUi()
        {
            _activeStep = -1;
            Color pending = Color.FromArgb(170, 178, 192);
            Color pendingText = Color.FromArgb(110, 118, 132);
            for (int i = 0; i < 5; i++)
            {
                _stepIcons[i].Text = "○";
                _stepIcons[i].ForeColor = pending;
                _stepLabels[i].ForeColor = pendingText;
                _stepLabels[i].Font = new Font(_stepLabels[i].Font, FontStyle.Regular);
            }
            _progressBar.Value = 2;
        }

        private void MarkStepActive(int idx)
        {
            if (idx < 0 || idx >= 5) return;
            Color okGreen = Color.FromArgb(22, 148, 86);
            Color activeBlue = Color.FromArgb(30, 86, 196);
            Color ink = Color.FromArgb(24, 28, 36);

            for (int i = 0; i < idx; i++)
            {
                _stepIcons[i].Text = "✓";
                _stepIcons[i].ForeColor = okGreen;
                _stepLabels[i].ForeColor = ink;
                _stepLabels[i].Font = new Font(_stepLabels[i].Font, FontStyle.Regular);
            }
            _stepIcons[idx].Text = "●";
            _stepIcons[idx].ForeColor = activeBlue;
            _stepLabels[idx].ForeColor = ink;
            _stepLabels[idx].Font = new Font(_stepLabels[idx].Font, FontStyle.Bold);
            _activeStep = idx;

            int[] stepPercent = new int[] { 18, 45, 65, 86, 96 };
            if (_progressBar.Value < stepPercent[idx])
            {
                _progressBar.Value = stepPercent[idx];
            }
        }

        private void MarkAllDone()
        {
            Color okGreen = Color.FromArgb(22, 148, 86);
            Color ink = Color.FromArgb(24, 28, 36);
            for (int i = 0; i < 5; i++)
            {
                _stepIcons[i].Text = "✓";
                _stepIcons[i].ForeColor = okGreen;
                _stepLabels[i].ForeColor = ink;
                _stepLabels[i].Font = new Font(_stepLabels[i].Font, FontStyle.Regular);
            }
            _progressBar.Value = 100;
        }

        private void MarkFailed()
        {
            int idx = _activeStep >= 0 ? _activeStep : 0;
            _stepIcons[idx].Text = "✕";
            _stepIcons[idx].ForeColor = Color.FromArgb(204, 48, 48);
            _stepLabels[idx].ForeColor = Color.FromArgb(164, 34, 34);
            _stepLabels[idx].Font = new Font(_stepLabels[idx].Font, FontStyle.Bold);
        }

        private void AppendLineUi(string line)
        {
            if (line == null) return;
            string cleaned = line.TrimEnd();
            if (cleaned.Length == 0) return;

            _logBuffer.AppendLine(cleaned);
            _logBox.AppendText(cleaned + Environment.NewLine);
            _statusLabel.Text = cleaned;

            if (cleaned.StartsWith("[1/5]")) MarkStepActive(0);
            else if (cleaned.StartsWith("[2/5]")) MarkStepActive(1);
            else if (cleaned.StartsWith("[3/5]")) MarkStepActive(2);
            else if (cleaned.StartsWith("[4/5]")) MarkStepActive(3);
            else if (cleaned.StartsWith("[5/5]")) MarkStepActive(4);
        }

        private void OnFormShown(object sender, EventArgs e)
        {
            StartBootstrap(_currentNoMirror);
        }

        private void StartBootstrap(bool noMirror)
        {
            if (_running) return;
            _currentNoMirror = noMirror;
            _cancelled = false;
            _running = true;
            _logBuffer.Length = 0;
            _logBox.Clear();
            ResetStepsUi();
            SetButtonsMode(false);
            _cancelBtn.Enabled = true;

            string scriptPath = Path.Combine(_appDir, "setup", "install_runtime.ps1");
            if (!File.Exists(scriptPath))
            {
                _running = false;
                MarkFailed();
                AppendLineUi(_isZh
                    ? "缺少初始化脚本：" + scriptPath
                    : "Missing bootstrap script: " + scriptPath);
                _statusLabel.Text = _isZh ? "初始化脚本缺失，请重新完整解压" : "Bootstrap script missing";
                SetButtonsMode(true);
                SetLogExpanded(true);
                return;
            }

            List<string> psArgs = new List<string>();
            psArgs.Add("-NoProfile");
            psArgs.Add("-ExecutionPolicy");
            psArgs.Add("Bypass");
            psArgs.Add("-File");
            psArgs.Add(scriptPath);
            psArgs.Add("-NoLaunch");
            if (_repair) psArgs.Add("-Repair");
            if (noMirror) psArgs.Add("-NoMirror");

            _statusLabel.Text = _isZh ? "正在启动环境初始化..." : "Starting runtime setup...";

            Thread worker = new Thread(delegate ()
            {
                int exitCode = -1;
                try
                {
                    ProcessStartInfo psi = new ProcessStartInfo();
                    psi.FileName = Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.System), @"WindowsPowerShell\v1.0\powershell.exe");
                    if (!File.Exists(psi.FileName)) psi.FileName = "powershell.exe";
                    psi.Arguments = Program.JoinArgs(psArgs);
                    psi.WorkingDirectory = _appDir;
                    psi.UseShellExecute = false;
                    psi.CreateNoWindow = true;
                    psi.RedirectStandardOutput = true;
                    psi.RedirectStandardError = true;
                    psi.StandardOutputEncoding = Encoding.UTF8;
                    psi.StandardErrorEncoding = Encoding.UTF8;

                    Process proc = new Process();
                    proc.StartInfo = psi;
                    proc.OutputDataReceived += delegate (object s, DataReceivedEventArgs ev)
                    {
                        if (ev.Data != null) SafeInvoke(delegate () { AppendLineUi(ev.Data); });
                    };
                    proc.ErrorDataReceived += delegate (object s, DataReceivedEventArgs ev)
                    {
                        if (ev.Data != null) SafeInvoke(delegate () { AppendLineUi("[ERR] " + ev.Data); });
                    };

                    _proc = proc;
                    proc.Start();
                    proc.BeginOutputReadLine();
                    proc.BeginErrorReadLine();
                    proc.WaitForExit();
                    exitCode = proc.ExitCode;
                }
                catch (Exception ex)
                {
                    SafeInvoke(delegate () { AppendLineUi("[ERR] " + ex.Message); });
                    exitCode = 1;
                }
                finally
                {
                    _proc = null;
                    _running = false;
                }

                SafeInvoke(delegate () { OnBootstrapFinished(exitCode); });
            });
            worker.IsBackground = true;
            worker.Start();
        }

        private void SafeInvoke(MethodInvoker action)
        {
            if (IsDisposed || !IsHandleCreated) return;
            try
            {
                BeginInvoke(action);
            }
            catch
            {
            }
        }

        private void OnBootstrapFinished(int exitCode)
        {
            if (_cancelled)
            {
                _exitCodeResult = 1;
                Close();
                return;
            }

            if (exitCode == 0)
            {
                MarkAllDone();
                _statusLabel.Text = _noLaunch
                    ? (_isZh ? "运行环境已就绪" : "Runtime setup complete")
                    : (_isZh ? "初始化完成，正在启动主程序..." : "Setup complete, launching MaaSilverPalace...");
                _exitCodeResult = 0;
                if (!_noLaunch)
                {
                    Program.LaunchMainApp(_appDir, _passthrough);
                }
                System.Windows.Forms.Timer closeTimer = new System.Windows.Forms.Timer();
                closeTimer.Interval = 500;
                closeTimer.Tick += delegate (object s, EventArgs ev)
                {
                    closeTimer.Stop();
                    closeTimer.Dispose();
                    Close();
                };
                closeTimer.Start();
                return;
            }

            _exitCodeResult = exitCode == 0 ? 1 : exitCode;
            MarkFailed();
            _statusLabel.Text = _isZh
                ? string.Format("初始化失败（退出码 {0}），可查看日志重试", exitCode)
                : string.Format("Setup failed (exit code {0}). Check log and retry.", exitCode);
            SetButtonsMode(true);
            SetLogExpanded(true);
        }

        private void KillActiveProcess()
        {
            Process proc = _proc;
            if (proc == null) return;
            try
            {
                if (!proc.HasExited)
                {
                    ProcessStartInfo killInfo = new ProcessStartInfo();
                    killInfo.FileName = "taskkill.exe";
                    killInfo.Arguments = string.Format("/PID {0} /T /F", proc.Id);
                    killInfo.CreateNoWindow = true;
                    killInfo.UseShellExecute = false;
                    using (Process kp = Process.Start(killInfo))
                    {
                        if (kp != null) kp.WaitForExit(3000);
                    }
                }
            }
            catch
            {
                try { if (!proc.HasExited) proc.Kill(); } catch { }
            }
        }

        private void OnToggleLogClick(object sender, EventArgs e)
        {
            SetLogExpanded(!_logExpanded);
        }

        private void OnCancelClick(object sender, EventArgs e)
        {
            _cancelled = true;
            _cancelBtn.Enabled = false;
            _statusLabel.Text = _isZh ? "正在取消..." : "Cancelling...";
            KillActiveProcess();
            if (!_running)
            {
                _exitCodeResult = 1;
                Close();
            }
        }

        private void OnRetryClick(object sender, EventArgs e)
        {
            StartBootstrap(_currentNoMirror);
        }

        private void OnNoMirrorRetryClick(object sender, EventArgs e)
        {
            StartBootstrap(true);
        }

        private void OnOfflineClick(object sender, EventArgs e)
        {
            try
            {
                Process.Start(new ProcessStartInfo(ReleasesUrl) { UseShellExecute = true });
            }
            catch
            {
            }
        }

        private void OnCopyLogClick(object sender, EventArgs e)
        {
            try
            {
                string content = _logBuffer.ToString();
                if (content.Length > 0)
                {
                    Clipboard.SetText(content);
                    _copyLogBtn.Text = _isZh ? "已复制" : "Copied";
                }
            }
            catch
            {
            }
        }

        private void OnFormClosing(object sender, FormClosingEventArgs e)
        {
            if (_running)
            {
                _cancelled = true;
                KillActiveProcess();
            }
        }
    }
}
