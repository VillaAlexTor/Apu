package app.apu.familia

import android.app.Application
import app.apu.familia.data.PairingRepository
import app.apu.familia.data.PhoneInstallation
import app.apu.familia.data.wire.PairingApi
import app.apu.familia.pairing.Installation
import app.apu.familia.pairing.Pairing
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.HiltAndroidApp
import dagger.hilt.components.SingletonComponent
import java.time.Clock
import java.util.concurrent.TimeUnit
import javax.inject.Singleton
import javax.inject.Inject
import app.apu.familia.location.Sharing
import app.apu.familia.data.wire.LocationApi
import app.apu.familia.data.wire.UsageApi
import app.apu.familia.usage.UsageProtocol
import app.apu.familia.usage.DailyGoals
import app.apu.familia.limits.LimitStore
import app.apu.familia.limits.BlockingController
import app.apu.familia.limits.platformPolicy
import app.apu.familia.limits.platformPhone
import okhttp3.OkHttpClient
import retrofit2.Retrofit
import retrofit2.converter.gson.GsonConverterFactory

@HiltAndroidApp
class ApuApplication : Application() {
    @Inject lateinit var sharing: Sharing
    @Inject lateinit var usage: UsageProtocol
    @Inject lateinit var dailyGoals: DailyGoals
    @Inject lateinit var limits: LimitStore
    internal val blocking by lazy { BlockingController(platformPolicy(this), platformPhone(this)) }

    override fun onCreate() {
        super.onCreate()
        // A process restart can only release stale suspensions, never resume them.
        blocking.release()
        sharing.recover()
    }
}

@Module
@InstallIn(SingletonComponent::class)
abstract class PairingModule {
    @Binds @Singleton abstract fun pairing(repository: PairingRepository): Pairing
    @Binds @Singleton abstract fun installation(phone: PhoneInstallation): Installation

    companion object {
        @Provides fun clock(): Clock = Clock.systemUTC()

        @Provides @Singleton
        fun retrofit(): Retrofit = Retrofit.Builder()
            .baseUrl(BuildConfig.API_URL)
            .client(
                OkHttpClient.Builder()
                    .callTimeout(15, TimeUnit.SECONDS)
                    .followRedirects(false)
                    .followSslRedirects(false)
                    .retryOnConnectionFailure(false)
                    .build(),
            )
            .addConverterFactory(GsonConverterFactory.create())
            .build()

        @Provides fun api(retrofit: Retrofit): PairingApi = retrofit.create(PairingApi::class.java)
        @Provides fun locations(retrofit: Retrofit): LocationApi = retrofit.create(LocationApi::class.java)
        @Provides fun usage(retrofit: Retrofit): UsageApi = retrofit.create(UsageApi::class.java)
    }
}
