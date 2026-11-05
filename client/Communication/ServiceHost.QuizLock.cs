using SafeExamBrowser.Communication.Contracts.QuizLock;

namespace SafeExamBrowser.Service.Communication
{
    internal partial class ServiceHost : IQuizLockCommunication
    {
        public string Exchange(string request)
        {
            return global::QuizLock.Windows.ServiceRuntime.Exchange(request);
        }
    }
}
