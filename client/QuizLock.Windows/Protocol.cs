using System.Collections.Generic;

namespace QuizLock.Windows
{
    public sealed class Request
    {
        public string op;
        public int pid;
        public int runtimePid;
        public string cycleId;
        public string token;
        public string password;
        public string deliveryId;
        public string profilePath;
        public string licenseCode;
        public string newPassword;
        public SettingsInput settings;
        public string releaseId;
    }

    public sealed class Reply
    {
        public bool ok;
        public bool authorized;
        public string error;
        public ClientStatus status;
        public SettingsView settings;
    }

    public sealed class ClientStatus
    {
        public UpdateInfo update;
        public LicenseInfo license;
        public bool lockOnly;
        public string settingsSource;
        public string mode;
        public string phase;
        public string cycleId;
        public string playUrl;
        public string profilePath;
        public string token;
        public bool restoreAuthorized;
        public int intervalSeconds;
        public long remainingSeconds;
        public int questionCount;
        public int pendingAnswers;
        public bool connected;
        public bool passwordReady;
        public string lastError;
        public bool sessionRunning;
        public List<ReminderInfo> reminders;
    }

    public sealed class UpdateInfo
    {
        public string checkError;
        public string currentVersion;
        public UpdateRelease release;
        public string state;
        public string targetVersion;
        public string error;
    }

    public sealed class UpdateRelease
    {
        public string id;
        public string version;
        public string notes;
    }

    public sealed class ReminderInfo
    {
        public string deliveryId;
        public string content;
        public string expiresAt;
    }

    public sealed class LicenseInfo
    {
        public string state;
        public string label;
        public bool authorized;
        public string machineId;
        public string licenseId;
        public string term;
        public string startsAt;
        public string expiresAt;
        public string lastCalibratedAt;
    }

    public sealed class SettingsInput
    {
        public bool useLocal;
        public PolicyInfo policy;
    }

    public sealed class SettingsView
    {
        public bool useLocal;
        public PolicyInfo policy;
        public List<BookInfo> books;
        public List<LessonInfo> lessons;
    }

    public sealed class PolicyInfo
    {
        public int intervalSeconds;
        public long policyVersion;
        public List<ScopeInfo> questionScopes;
    }

    public sealed class ScopeInfo
    {
        public List<int> grades;
        public List<int> subjectIds;
        public List<long> textbookIds;
        public List<string> semesters;
        public List<string> kinds;
        public RangeInfo lessonRange;
        public List<long> lessonIds;
        public Dictionary<string,int> catalogVersions;
    }

    public sealed class RangeInfo
    {
        public long textbookId;
        public long fromLessonId;
        public long toLessonId;
    }

    public sealed class BookInfo
    {
        public long id;
        public int grade;
        public int subjectId;
        public string semester;
        public string edition;
        public int revision;
    }

    public sealed class LessonInfo
    {
        public long id;
        public long textbookId;
        public string name;
        public int position;
    }
}
