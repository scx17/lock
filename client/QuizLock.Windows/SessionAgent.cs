using System;
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Security.Principal;
using System.Text;

namespace QuizLock.Windows
{
    public static class SessionAgent
    {
        [StructLayout(LayoutKind.Sequential)] private struct Session { public int id; public IntPtr station; public int state; }
        [StructLayout(LayoutKind.Sequential, CharSet = CharSet.Unicode)] private struct Startup { public int size; public string reserved; public string desktop; public string title; public int x,y,width,height,xChars,yChars,fill,flags; public short show,reserved2; public IntPtr reservedPtr,input,output,error; }
        [StructLayout(LayoutKind.Sequential)] private struct ProcessInformation { public IntPtr process,thread; public int pid,tid; }
        [DllImport("wtsapi32.dll")] private static extern bool WTSEnumerateSessions(IntPtr server,int reserved,int version,out IntPtr sessions,out int count);
        [DllImport("wtsapi32.dll")] private static extern void WTSFreeMemory(IntPtr pointer);
        [DllImport("wtsapi32.dll")] private static extern bool WTSQueryUserToken(int session,out IntPtr token);
        [DllImport("advapi32.dll",SetLastError=true)] private static extern bool OpenProcessToken(IntPtr process,int access,out IntPtr token);
        [DllImport("userenv.dll",SetLastError=true)] private static extern bool CreateEnvironmentBlock(out IntPtr environment,IntPtr token,bool inherit);
        [DllImport("userenv.dll")] private static extern bool DestroyEnvironmentBlock(IntPtr environment);
        [DllImport("advapi32.dll",CharSet=CharSet.Unicode,SetLastError=true)] private static extern bool CreateProcessAsUser(IntPtr token,string application,StringBuilder command,IntPtr processAttributes,IntPtr threadAttributes,bool inherit,int flags,IntPtr environment,string directory,ref Startup startup,out ProcessInformation information);
        [DllImport("kernel32.dll")] private static extern bool CloseHandle(IntPtr handle);

        public static bool Running(int pid) { if(pid<=0)return false;try{using(var process=Process.GetProcessById(pid))return !process.HasExited;}catch(ArgumentException){return false;} }

        public static bool OwnedBy(int pid,string sid)
        {
            if(pid<=0)return false;
            IntPtr token=IntPtr.Zero;
            try{using(var process=Process.GetProcessById(pid)){if(process.SessionId<=0||!OpenProcessToken(process.Handle,8,out token))return false;using(var identity=new WindowsIdentity(token))return identity.User?.Value==sid;}}
            catch{return false;}finally{if(token!=IntPtr.Zero)CloseHandle(token);}
        }

        public static bool ExpectedProcess(int runtimePid,int callerPid,string filename,string sid)
        {
            if(!OwnedBy(runtimePid,sid))return false;
            try{using(var runtime=Process.GetProcessById(runtimePid))using(var caller=Process.GetProcessById(callerPid))return runtime.SessionId==caller.SessionId&&string.Equals(runtime.MainModule.FileName,filename,StringComparison.OrdinalIgnoreCase);}
            catch{return false;}
        }

        public static Process Existing(string filename,string sid)
        {
            foreach(var process in Process.GetProcessesByName("QuizLock.Agent"))
            {
                try{if(!process.HasExited&&OwnedBy(process.Id,sid)&&string.Equals(process.MainModule.FileName,filename,StringComparison.OrdinalIgnoreCase))return process;}catch{}
                process.Dispose();
            }
            return null;
        }

        public static Process Start(string filename,string managedSid)
        {
            IntPtr sessions;
            int count;
            if(!WTSEnumerateSessions(IntPtr.Zero,0,1,out sessions,out count))return null;
            try
            {
                var size=Marshal.SizeOf(typeof(Session));
                for(var index=0;index<count;index++)
                {
                    var session=(Session)Marshal.PtrToStructure(IntPtr.Add(sessions,index*size),typeof(Session));
                    if(session.id<=0||session.state!=0)continue;
                    IntPtr token;
                    if(!WTSQueryUserToken(session.id,out token))continue;
                    IntPtr environment=IntPtr.Zero;
                    try
                    {
                        using(var identity=new WindowsIdentity(token)){if(identity.User?.Value!=managedSid)continue;}
                        if(!CreateEnvironmentBlock(out environment,token,false))continue;
                        var startup=new Startup{size=Marshal.SizeOf(typeof(Startup)),desktop="winsta0\\default"};
                        ProcessInformation process;
                        if(!CreateProcessAsUser(token,filename,new StringBuilder("\""+filename+"\""),IntPtr.Zero,IntPtr.Zero,false,0x400|0x08000000,environment,System.IO.Path.GetDirectoryName(filename),ref startup,out process))continue;
                        CloseHandle(process.thread);CloseHandle(process.process);
                        return Process.GetProcessById(process.pid);
                    }
                    finally{if(environment!=IntPtr.Zero)DestroyEnvironmentBlock(environment);CloseHandle(token);}
                }
            }
            finally{WTSFreeMemory(sessions);}
            return null;
        }
    }
}
