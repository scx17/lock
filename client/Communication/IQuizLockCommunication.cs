using System.ServiceModel;

namespace SafeExamBrowser.Communication.Contracts.QuizLock
{
    [ServiceContract]
    public interface IQuizLockCommunication
    {
        [OperationContract]
        string Exchange(string request);
    }
}
