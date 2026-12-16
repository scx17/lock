using System;
using System.IO;
using System.Runtime.CompilerServices;
using System.Runtime.InteropServices;

[assembly: InternalsVisibleTo("QuizLock.Windows.Tests")]

namespace QuizLock.Windows
{
    public struct LockMuteDecision
    {
        public bool Holding;
        public bool PreviousMuted;
        public bool WriteMute;
        public bool Mute;
    }

    public static class LockMute
    {
        public static LockMuteDecision Decide(bool holding, bool previousMuted, bool locked, bool currentlyMuted)
        {
            if (locked)
            {
                return new LockMuteDecision { Holding = true, PreviousMuted = holding ? previousMuted : currentlyMuted, WriteMute = !currentlyMuted, Mute = true };
            }
            if (!holding) return new LockMuteDecision { Holding = false, PreviousMuted = previousMuted, WriteMute = false, Mute = currentlyMuted };
            return new LockMuteDecision { Holding = false, PreviousMuted = previousMuted, WriteMute = previousMuted != currentlyMuted, Mute = previousMuted };
        }
    }

    public sealed class SystemMute
    {
        private readonly string path;

        public SystemMute() : this(Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "QuizLock", "lock-mute.txt")) { }

        public SystemMute(string path) { this.path = path; }

        public static bool TryReadMuted(out bool muted) { return TryGetMuted(out muted); }

        public static bool TryWriteMuted(bool muted) { return TrySetMuted(muted); }

        public void Apply(bool locked)
        {
            if (TryGetMuted(out var current)) Apply(locked, current, TrySetMuted);
        }

        internal void Apply(bool locked, bool current, Func<bool, bool> setMuted)
        {
            try
            {
                var saved = File.Exists(path) ? File.ReadAllText(path).Trim() : null;
                // 损坏的记录仍表示有待恢复的静音。锁屏前状态不明时，解锁后恢复声音。
                var decision = LockMute.Decide(saved != null, saved == "1", locked, current);
                // 先提交恢复记录，再静音。后续轮询沿用同一份记录。
                if (decision.Holding && saved != "0" && saved != "1") MediaStateFile.Write(path, decision.PreviousMuted ? "1" : "0");
                if (decision.WriteMute && !setMuted(decision.Mute)) return;
                if (!decision.Holding && saved != null) File.Delete(path);
            }
            catch (IOException) { }
            catch (UnauthorizedAccessException) { }
        }

        private static bool TryGetMuted(out bool muted)
        {
            muted = false;
            try
            {
                int value;
                using (var endpoint = Endpoint())
                {
                    if (endpoint.Volume.GetMute(out value) != 0) return false;
                }
                muted = value != 0;
                return true;
            }
            catch (COMException) { return false; }
            catch (InvalidCastException) { return false; }
            catch (FileNotFoundException) { return false; }
        }

        private static bool TrySetMuted(bool muted)
        {
            try
            {
                var context = Guid.Empty;
                using (var endpoint = Endpoint())
                {
                    return endpoint.Volume.SetMute(muted ? 1 : 0, ref context) == 0;
                }
            }
            catch (COMException) { return false; }
            catch (InvalidCastException) { return false; }
            catch (FileNotFoundException) { return false; }
        }

        private static EndpointVolume Endpoint()
        {
            var enumerator = (IMMDeviceEnumerator)new MMDeviceEnumeratorCom();
            try
            {
                IMMDevice device;
                Marshal.ThrowExceptionForHR(enumerator.GetDefaultAudioEndpoint(0, 0, out device));
                try
                {
                    var iid = typeof(IAudioEndpointVolume).GUID;
                    object volume;
                    Marshal.ThrowExceptionForHR(device.Activate(ref iid, 1, IntPtr.Zero, out volume));
                    return new EndpointVolume((IAudioEndpointVolume)volume);
                }
                finally { Marshal.ReleaseComObject(device); }
            }
            finally { Marshal.ReleaseComObject(enumerator); }
        }

        private sealed class EndpointVolume : IDisposable
        {
            public readonly IAudioEndpointVolume Volume;
            public EndpointVolume(IAudioEndpointVolume volume) { Volume = volume; }
            public void Dispose() { Marshal.ReleaseComObject(Volume); }
        }
    }

    [ComImport, Guid("BCDE0395-E52F-467C-8E3D-C4579291692E")]
    internal class MMDeviceEnumeratorCom { }

    [ComImport, Guid("A95664D2-9614-4F35-A746-DE8DB63617E6"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IMMDeviceEnumerator
    {
        [PreserveSig] int EnumAudioEndpoints(int dataFlow, int stateMask, out IntPtr devices);
        [PreserveSig] int GetDefaultAudioEndpoint(int dataFlow, int role, out IMMDevice device);
        [PreserveSig] int GetDevice([MarshalAs(UnmanagedType.LPWStr)] string id, out IMMDevice device);
        [PreserveSig] int RegisterEndpointNotificationCallback(IntPtr client);
        [PreserveSig] int UnregisterEndpointNotificationCallback(IntPtr client);
    }

    [ComImport, Guid("D666063F-1587-4E43-81F1-B948E807363F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IMMDevice
    {
        [PreserveSig] int Activate(ref Guid iid, int classContext, IntPtr activationParams, [MarshalAs(UnmanagedType.IUnknown)] out object instance);
        [PreserveSig] int OpenPropertyStore(int access, out IntPtr store);
        [PreserveSig] int GetId([MarshalAs(UnmanagedType.LPWStr)] out string id);
        [PreserveSig] int GetState(out int state);
    }

    [ComImport, Guid("5CDF2C82-841E-4546-9722-0CF74078229A"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    internal interface IAudioEndpointVolume
    {
        [PreserveSig] int RegisterControlChangeNotify(IntPtr notify);
        [PreserveSig] int UnregisterControlChangeNotify(IntPtr notify);
        [PreserveSig] int GetChannelCount(out uint count);
        [PreserveSig] int SetMasterVolumeLevel(float levelDb, ref Guid context);
        [PreserveSig] int SetMasterVolumeLevelScalar(float level, ref Guid context);
        [PreserveSig] int GetMasterVolumeLevel(out float levelDb);
        [PreserveSig] int GetMasterVolumeLevelScalar(out float level);
        [PreserveSig] int SetChannelVolumeLevel(uint channel, float levelDb, ref Guid context);
        [PreserveSig] int SetChannelVolumeLevelScalar(uint channel, float level, ref Guid context);
        [PreserveSig] int GetChannelVolumeLevel(uint channel, out float levelDb);
        [PreserveSig] int GetChannelVolumeLevelScalar(uint channel, out float level);
        [PreserveSig] int SetMute(int mute, ref Guid context);
        [PreserveSig] int GetMute(out int mute);
        [PreserveSig] int GetVolumeStepInfo(out uint step, out uint stepCount);
        [PreserveSig] int VolumeStepUp(ref Guid context);
        [PreserveSig] int VolumeStepDown(ref Guid context);
        [PreserveSig] int QueryHardwareSupport(out uint support);
        [PreserveSig] int GetVolumeRange(out float minDb, out float maxDb, out float incrementDb);
    }
}
